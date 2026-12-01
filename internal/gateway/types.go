package gateway

import (
	"context"
	"time"
)

type Event struct {
	ID           string    `json:"id"`
	At           time.Time `json:"at"`
	Model        string    `json:"model"`
	Provider     string    `json:"provider"`
	Status       int       `json:"status"`
	LatencyMS    float64   `json:"latency_ms"`
	OverheadMS   float64   `json:"overhead_ms"`
	Attempts     int       `json:"attempts"`
	Cached       bool      `json:"cached"`
	Stream       bool      `json:"stream"`
	InputTokens  int64     `json:"input_tokens"`
	OutputTokens int64     `json:"output_tokens"`
	Cost         float64   `json:"cost"`
	Saved        float64   `json:"saved"`
	UsageKnown   bool      `json:"usage_known"`
}
type Cached struct {
	Body         []byte  `json:"body"`
	Provider     string  `json:"provider"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	Cost         float64 `json:"cost"`
	UsageKnown   bool    `json:"usage_known"`
}
type Cache interface {
	Get(context.Context, string) (Cached, error)
	Set(context.Context, string, Cached, time.Duration) error
	Allow(context.Context, string, int) (bool, error)
	Ping(context.Context) error
}
type Recorder interface {
	Record(Event)
	Overview(context.Context) (any, error)
	Ping(context.Context) error
}
