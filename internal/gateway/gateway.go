package gateway

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const maxBody = 1 << 20
const maxResponse = 8 << 20

type Gateway struct {
	Config   Config
	Cache    Cache
	Recorder Recorder
	Client   *http.Client
	APIKey   string
	AdminKey string
}

func New(c Config, cache Cache, recorder Recorder, key, admin string) *Gateway {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 256
	tr.MaxIdleConnsPerHost = 128
	tr.ResponseHeaderTimeout = time.Duration(c.AttemptTimeoutSeconds) * time.Second
	return &Gateway{c, cache, recorder, &http.Client{Transport: tr, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}, key, admin}
}
func (g *Gateway) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	m.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if g.Cache.Ping(ctx) != nil || g.Recorder.Ping(ctx) != nil {
			apiError(w, 503, "Dependencies unavailable")
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ready"})
	})
	m.Handle("POST /v1/chat/completions", g.auth(g.APIKey, http.HandlerFunc(g.chat)))
	m.Handle("GET /v1/models", g.auth(g.APIKey, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"object": "list", "data": []any{map[string]any{"id": g.Config.Model, "object": "model", "owned_by": "switchboard"}}})
	})))
	m.Handle("GET /admin/overview", g.auth(g.AdminKey, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		data, err := g.Recorder.Overview(ctx)
		if err != nil {
			apiError(w, 503, "Analytics unavailable")
			return
		}
		writeJSON(w, 200, data)
	})))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		m.ServeHTTP(w, r)
	})
}
func (g *Gateway) auth(key string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if key == "" || subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			apiError(w, 401, "Invalid API key")
			return
		}
		next.ServeHTTP(w, r)
	})
}
func (g *Gateway) chat(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(g.Config.TimeoutSeconds)*time.Second)
	defer cancel()
	idBytes := make([]byte, 16)
	_, _ = rand.Read(idBytes)
	event := Event{ID: hex.EncodeToString(idBytes), At: start, Status: 500, Model: g.Config.Model}
	upstreamTime := time.Duration(0)
	defer func() {
		event.LatencyMS = float64(time.Since(start).Microseconds()) / 1000
		event.OverheadMS = math.Max(0, event.LatencyMS-float64(upstreamTime.Microseconds())/1000)
		g.Recorder.Record(event)
	}()
	w.Header().Set("X-Request-Id", event.ID)
	fail := func(status int, msg string) { event.Status = status; apiError(w, status, msg) }
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		fail(413, "Request exceeds 1 MiB")
		return
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal(raw, &payload) != nil || payload == nil {
		fail(400, "Invalid JSON object")
		return
	}
	var model string
	if json.Unmarshal(payload["model"], &model) != nil || model != g.Config.Model {
		fail(400, "Unknown model; use /v1/models")
		return
	}
	var messages []map[string]json.RawMessage
	if json.Unmarshal(payload["messages"], &messages) != nil || len(messages) == 0 {
		fail(400, "messages must be a nonempty array")
		return
	}
	for _, m := range messages {
		var role string
		if json.Unmarshal(m["role"], &role) != nil || role == "" {
			fail(400, "Each message requires a role")
			return
		}
	}
	if v, ok := payload["stream"]; ok && json.Unmarshal(v, &event.Stream) != nil {
		fail(400, "stream must be a boolean")
		return
	}
	identity := sha256.Sum256([]byte(g.APIKey))
	allowed, err := g.Cache.Allow(ctx, hex.EncodeToString(identity[:]), g.Config.RateLimitPerMinute)
	if err != nil {
		fail(503, "Rate limiter unavailable")
		return
	}
	if !allowed {
		w.Header().Set("Retry-After", "60")
		fail(429, "Rate limit exceeded")
		return
	}
	canonical, _ := json.Marshal(payload)
	configJSON, _ := json.Marshal(g.Config.Providers)
	hash := sha256.New()
	hash.Write(identity[:])
	hash.Write(configJSON)
	hash.Write(canonical)
	cacheKey := "completion:" + hex.EncodeToString(hash.Sum(nil))
	// Caching is explicit: do not silently make stochastic requests deterministic.
	cacheable := !event.Stream && r.Header.Get("X-Switchboard-Cache") == "true" && g.Config.CacheTTLSeconds > 0
	if cacheable {
		c, e := g.Cache.Get(ctx, cacheKey)
		if e == nil {
			event.Cached = true
			event.Provider = c.Provider
			event.InputTokens = c.InputTokens
			event.OutputTokens = c.OutputTokens
			event.Saved = c.Cost
			event.UsageKnown = c.UsageKnown
			event.Status = 200
			w.Header().Set("X-Switchboard-Cache", "HIT")
			w.Header().Set("X-Switchboard-Provider", c.Provider)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			_, _ = w.Write(c.Body)
			return
		}
	}
	w.Header().Set("X-Switchboard-Cache", "BYPASS")
	if cacheable {
		w.Header().Set("X-Switchboard-Cache", "MISS")
	}
	for _, provider := range g.Config.Providers {
		payload["model"], _ = json.Marshal(provider.Model)
		if event.Stream {
			payload["stream_options"] = json.RawMessage(`{"include_usage":true}`)
		}
		body, _ := json.Marshal(payload)
		for attempt := 0; attempt <= g.Config.Retries; attempt++ {
			if ctx.Err() != nil {
				fail(504, "Gateway deadline exceeded")
				return
			}
			if attempt > 0 {
				timer := time.NewTimer(time.Duration(50*(1<<attempt)) * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					fail(504, "Gateway deadline exceeded")
					return
				case <-timer.C:
				}
			}
			attemptCtx, stop := context.WithTimeout(ctx, time.Duration(g.Config.AttemptTimeoutSeconds)*time.Second)
			req, e := http.NewRequestWithContext(attemptCtx, http.MethodPost, strings.TrimRight(provider.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
			if e != nil {
				stop()
				fail(500, "Invalid provider configuration")
				return
			}
			req.Header.Set("Content-Type", "application/json")
			if key := os.Getenv(provider.APIKeyEnv); key != "" {
				req.Header.Set("Authorization", "Bearer "+key)
			}
			event.Attempts++
			event.Provider = provider.Name
			t := time.Now()
			resp, e := g.Client.Do(req)
			if e != nil {
				upstreamTime += time.Since(t)
				stop()
				continue
			}
			if resp.StatusCode != 200 {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 65536))
				resp.Body.Close()
				upstreamTime += time.Since(t)
				stop()
				if resp.StatusCode == 408 || resp.StatusCode == 429 || resp.StatusCode >= 500 {
					continue
				}
				if resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 404 {
					break
				}
				if resp.StatusCode >= 400 && resp.StatusCode < 500 {
					fail(resp.StatusCode, "Provider rejected request")
					return
				}
				break
			}
			w.Header().Set("X-Switchboard-Provider", provider.Name)
			w.Header().Set("X-Switchboard-Attempts", strconv.Itoa(event.Attempts))
			if event.Stream {
				if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
					resp.Body.Close()
					upstreamTime += time.Since(t)
					stop()
					continue
				}
				event.Status = 200
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Accel-Buffering", "no")
				w.WriteHeader(200)
				if err := copyStream(w, resp.Body, &event, provider); err != nil {
					event.Status = 502
					slog.Warn("stream interrupted", "request_id", event.ID)
				}
				resp.Body.Close()
				upstreamTime += time.Since(t)
				stop()
				return // Never retry a committed stream.
			}
			response, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
			resp.Body.Close()
			upstreamTime += time.Since(t)
			stop()
			if readErr != nil || len(response) > maxResponse || !validCompletion(response) {
				continue
			}
			readUsage(response, &event, provider)
			if cacheable {
				c := Cached{response, provider.Name, event.InputTokens, event.OutputTokens, event.Cost, event.UsageKnown}
				if e := g.Cache.Set(ctx, cacheKey, c, time.Duration(g.Config.CacheTTLSeconds)*time.Second); e != nil {
					slog.Warn("cache write failed", "request_id", event.ID)
				}
			}
			event.Status = 200
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			_, _ = w.Write(response)
			return
		}
	}
	if ctx.Err() != nil {
		fail(504, "Gateway deadline exceeded")
	} else {
		fail(502, "All providers unavailable")
	}
}

// Successful chat responses must contain choices; do not cache HTML, null, or error objects.
func validCompletion(b []byte) bool {
	var response struct {
		Choices []json.RawMessage `json:"choices"`
		Error   json.RawMessage   `json:"error"`
	}
	return json.Unmarshal(b, &response) == nil && len(response.Choices) > 0 && len(response.Error) == 0
}

func readUsage(b []byte, e *Event, p Provider) {
	var value struct {
		Usage *struct {
			Input  int64 `json:"prompt_tokens"`
			Output int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(b, &value) == nil && value.Usage != nil && value.Usage.Input >= 0 && value.Usage.Output >= 0 {
		e.InputTokens = value.Usage.Input
		e.OutputTokens = value.Usage.Output
		e.UsageKnown = true
		e.Cost = (float64(e.InputTokens)*p.InputPerMillion + float64(e.OutputTokens)*p.OutputPerMillion) / 1e6
	}
}
func copyStream(w http.ResponseWriter, body io.Reader, event *Event, p Provider) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), maxBody)
	done := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "[DONE]" {
				done = true
			} else {
				readUsage([]byte(data), event, p)
			}
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
		if line == "" {
			if err := http.NewResponseController(w).Flush(); err != nil {
				return err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if !done {
		return io.ErrUnexpectedEOF
	}
	return nil
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func apiError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"message": msg, "type": "gateway_error", "code": status}})
}
