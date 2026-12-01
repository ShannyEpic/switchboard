package storage

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ShannyEpic/switchboard/internal/gateway"
	"github.com/redis/go-redis/v9"
)

type Redis struct{ Client *redis.Client }

func NewRedis(address string) (*Redis, error) {
	o, e := redis.ParseURL(address)
	if e != nil {
		return nil, e
	}
	o.DialTimeout = time.Second
	o.ReadTimeout = time.Second
	o.WriteTimeout = time.Second
	o.MaxRetries = 0
	return &Redis{redis.NewClient(o)}, nil
}
func (r *Redis) Ping(ctx context.Context) error { return r.Client.Ping(ctx).Err() }
func (r *Redis) Get(ctx context.Context, key string) (gateway.Cached, error) {
	var c gateway.Cached
	b, e := r.Client.Get(ctx, "sb:"+key).Bytes()
	if e != nil {
		return c, e
	}
	e = json.Unmarshal(b, &c)
	return c, e
}
func (r *Redis) Set(ctx context.Context, key string, c gateway.Cached, ttl time.Duration) error {
	b, e := json.Marshal(c)
	if e != nil {
		return e
	}
	return r.Client.Set(ctx, "sb:"+key, b, ttl).Err()
}

// One atomic operation across replicas; expiry is relative to the first request.
var limiter = redis.NewScript(`local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('EXPIRE',KEYS[1],60) end; return n`)

func (r *Redis) Allow(ctx context.Context, key string, limit int) (bool, error) {
	n, e := limiter.Run(ctx, r.Client, []string{"sb:limit:" + key}).Int()
	return n <= limit, e
}
