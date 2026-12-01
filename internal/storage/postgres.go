package storage

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ShannyEpic/switchboard/internal/gateway"
	"github.com/jackc/pgx/v5/pgxpool"
)

const schema = `CREATE TABLE IF NOT EXISTS requests (
 id text PRIMARY KEY, at timestamptz NOT NULL, model text NOT NULL, provider text NOT NULL,
 status integer NOT NULL, latency_ms double precision NOT NULL, overhead_ms double precision NOT NULL,
 attempts integer NOT NULL, cached boolean NOT NULL, stream boolean NOT NULL,
 input_tokens bigint NOT NULL, output_tokens bigint NOT NULL, cost double precision NOT NULL,
 saved double precision NOT NULL, usage_known boolean NOT NULL
);
CREATE INDEX IF NOT EXISTS requests_at_idx ON requests(at DESC);`

type Postgres struct {
	Pool    *pgxpool.Pool
	queue   chan gateway.Event
	wg      sync.WaitGroup
	Dropped atomic.Int64
}

func NewPostgres(ctx context.Context, url string) (*Postgres, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	config.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if _, err = pool.Exec(ctx, schema); err != nil {
		pool.Close()
		return nil, err
	}
	p := &Postgres{Pool: pool, queue: make(chan gateway.Event, 10000)}
	p.wg.Add(1)
	go p.run()
	return p, nil
}
func (p *Postgres) Ping(ctx context.Context) error { return p.Pool.Ping(ctx) }
func (p *Postgres) Record(e gateway.Event) {
	select {
	case p.queue <- e:
	default:
		p.Dropped.Add(1)
		slog.Warn("analytics queue full", "request_id", e.ID)
	}
}
func (p *Postgres) run() {
	defer p.wg.Done()
	for e := range p.queue {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, err := p.Pool.Exec(ctx, `INSERT INTO requests VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) ON CONFLICT DO NOTHING`, e.ID, e.At, e.Model, e.Provider, e.Status, e.LatencyMS, e.OverheadMS, e.Attempts, e.Cached, e.Stream, e.InputTokens, e.OutputTokens, e.Cost, e.Saved, e.UsageKnown)
		cancel()
		if err != nil {
			p.Dropped.Add(1)
			slog.Error("analytics insert failed", "request_id", e.ID)
		}
	}
}

// Close only after HTTP handlers finish; bounded writes drain the queue.
func (p *Postgres) Close() { close(p.queue); p.wg.Wait(); p.Pool.Close() }
func (p *Postgres) Overview(ctx context.Context) (any, error) {
	var summary struct {
		Requests      int64   `json:"requests"`
		SuccessRate   float64 `json:"success_rate"`
		CacheHitRate  float64 `json:"cache_hit_rate"`
		P99MS         float64 `json:"p99_ms"`
		P99OverheadMS float64 `json:"p99_overhead_ms"`
		Cost          float64 `json:"cost"`
		Saved         float64 `json:"saved"`
		Fallbacks     int64   `json:"fallbacks"`
		UnknownUsage  int64   `json:"unknown_usage"`
	}
	err := p.Pool.QueryRow(ctx, `SELECT count(*),coalesce(avg((status=200)::int)*100,0),coalesce(avg(cached::int)*100,0),coalesce(percentile_cont(0.99) WITHIN GROUP(ORDER BY latency_ms),0),coalesce(percentile_cont(0.99) WITHIN GROUP(ORDER BY overhead_ms),0),coalesce(sum(cost),0),coalesce(sum(saved),0),count(*) FILTER(WHERE attempts>1),count(*) FILTER(WHERE status=200 AND NOT usage_known) FROM requests WHERE at>now()-interval '24 hours'`).Scan(&summary.Requests, &summary.SuccessRate, &summary.CacheHitRate, &summary.P99MS, &summary.P99OverheadMS, &summary.Cost, &summary.Saved, &summary.Fallbacks, &summary.UnknownUsage)
	if err != nil {
		return nil, err
	}
	rows, err := p.Pool.Query(ctx, `SELECT row_to_json(r) FROM (SELECT * FROM requests ORDER BY at DESC LIMIT 50) r`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []json.RawMessage{}
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		events = append(events, json.RawMessage(b))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{"summary": summary, "requests": events, "dropped_events": p.Dropped.Load(), "window": "24h", "generated_at": time.Now()}, nil
}
