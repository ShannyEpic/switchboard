package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type memoryCache struct {
	mu      sync.Mutex
	values  map[string]Cached
	allowed bool
	fail    bool
}

func (c *memoryCache) Get(_ context.Context, k string) (Cached, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.values[k]
	if !ok {
		return v, errors.New("miss")
	}
	return v, nil
}
func (c *memoryCache) Set(_ context.Context, k string, v Cached, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.values[k] = v
	return nil
}
func (c *memoryCache) Allow(context.Context, string, int) (bool, error) {
	if c.fail {
		return false, errors.New("down")
	}
	return c.allowed, nil
}
func (c *memoryCache) Ping(context.Context) error { return nil }

type recorder struct{ events []Event }

func (r *recorder) Record(e Event)                        { r.events = append(r.events, e) }
func (r *recorder) Overview(context.Context) (any, error) { return r.events, nil }
func (r *recorder) Ping(context.Context) error            { return nil }

const completion = `{"id":"test","choices":[{"message":{"role":"assistant","content":"hello"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fixture(t *testing.T, handlers ...http.HandlerFunc) (*Gateway, *recorder) {
	t.Helper()
	providers := []Provider{}
	routes := map[string]http.HandlerFunc{}
	for i, h := range handlers {
		host := fmt.Sprintf("p%d.test", i)
		routes[host] = h
		providers = append(providers, Provider{Name: fmt.Sprintf("p%d", i), BaseURL: "http://" + host, Model: "upstream", InputPerMillion: 1, OutputPerMillion: 2})
	}
	r := &recorder{}
	c := Config{Providers: providers, Model: "switchboard", TimeoutSeconds: 3, AttemptTimeoutSeconds: 1, Retries: 1, RateLimitPerMinute: 100, CacheTTLSeconds: 300}
	g := New(c, &memoryCache{values: map[string]Cached{}, allowed: true}, r, "test-key-12345678", "admin-key-12345678")
	g.Client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		routes[req.URL.Host].ServeHTTP(w, req)
		return w.Result(), nil
	})
	return g, r
}
func request(g *Gateway, body string, cache bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer test-key-12345678")
	if cache {
		r.Header.Set("X-Switchboard-Cache", "true")
	}
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	return w
}

const body = `{"model":"switchboard","messages":[{"role":"user","content":"hello"}]}`

func TestFallbackAndCache(t *testing.T) {
	calls := 0
	g, r := fixture(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "outage", 503) }, func(w http.ResponseWriter, _ *http.Request) { calls++; fmt.Fprint(w, completion) })
	w := request(g, body, true)
	if w.Code != 200 || w.Header().Get("X-Switchboard-Provider") != "p1" || r.events[0].Attempts != 3 {
		t.Fatalf("fallback failed: %d %+v", w.Code, r.events)
	}
	w = request(g, body, true)
	if w.Header().Get("X-Switchboard-Cache") != "HIT" || calls != 1 || r.events[1].Cost != 0 || r.events[1].Saved <= 0 {
		t.Fatalf("cache accounting failed: %+v", r.events)
	}
}
func TestCacheOptInAndKey(t *testing.T) {
	calls := 0
	g, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) { calls++; fmt.Fprint(w, completion) })
	request(g, body, false)
	request(g, body, false)
	if calls != 2 {
		t.Fatal("cached without opt-in")
	}
	request(g, body, true)
	request(g, strings.Replace(body, "hello", "different", 1), true)
	if calls != 4 {
		t.Fatal("cache key failed to isolate prompts")
	}
}
func TestNoRetryClientError(t *testing.T) {
	calls := 0
	g, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) { calls++; http.Error(w, "private upstream error", 400) })
	w := request(g, body, false)
	if w.Code != 400 || calls != 1 || strings.Contains(w.Body.String(), "private") {
		t.Fatal("client error retried or leaked")
	}
}
func TestAuthValidationAndRateLimit(t *testing.T) {
	g, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, completion) })
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	for _, b := range []string{`{`, `null`, `{}`, `{"model":"other","messages":[]}`, `{"model":"switchboard","messages":[{}]}`} {
		if request(g, b, false).Code != 400 {
			t.Fatalf("accepted %s", b)
		}
	}
	if request(g, strings.Repeat("x", maxBody+1), false).Code != 413 {
		t.Fatal("body limit")
	}
	c := g.Cache.(*memoryCache)
	c.allowed = false
	if request(g, body, false).Code != 429 {
		t.Fatal("rate limit")
	}
	c.fail = true
	if request(g, body, false).Code != 503 {
		t.Fatal("limiter must fail closed")
	}
}
func TestStreamNoRetryAfterCommit(t *testing.T) {
	calls := 0
	g, r := fixture(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
	})
	w := request(g, strings.TrimSuffix(body, "}")+`,"stream":true}`, true)
	if w.Code != 200 || calls != 1 || r.events[0].Status != 502 || w.Header().Get("X-Switchboard-Cache") != "BYPASS" {
		t.Fatalf("unsafe stream retry %+v", r.events)
	}
}
func TestStreamUsage(t *testing.T) {
	g, r := fixture(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", completion)
	})
	w := request(g, strings.TrimSuffix(body, "}")+`,"stream":true}`, false)
	if w.Code != 200 || r.events[0].Status != 200 || !r.events[0].UsageKnown || r.events[0].Cost <= 0 {
		t.Fatal("stream usage missing")
	}
}
func TestUnavailable(t *testing.T) {
	g, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "outage", 503) })
	if request(g, body, false).Code != 502 {
		t.Fatal("expected 502")
	}
}
func TestAdminKeySeparation(t *testing.T) {
	g, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) {})
	r := httptest.NewRequest("GET", "/admin/overview", nil)
	r.Header.Set("Authorization", "Bearer test-key-12345678")
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("application key read analytics")
	}
}
func TestConfigRejectsUnsafeValues(t *testing.T) {
	g, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) {})
	c := g.Config
	if c.Validate() != nil {
		t.Fatal("valid config rejected")
	}
	c.Providers[0].BaseURL = "file:///etc/passwd"
	if c.Validate() == nil {
		t.Fatal("invalid URL accepted")
	}
}

func TestMalformedSuccessFallsBack(t *testing.T) {
	g, r := fixture(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"error":{"message":"unexpected"}}`) }, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, completion) })
	w := request(g, body, true)
	if w.Code != 200 || r.events[0].Provider != "p1" {
		t.Fatal("malformed response was accepted")
	}
}
func TestNetworkFailureFallsBack(t *testing.T) {
	g, r := fixture(t, func(w http.ResponseWriter, _ *http.Request) {}, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, completion) })
	transport := g.Client.Transport
	g.Client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "p0.test" {
			return nil, errors.New("connection reset")
		}
		return transport.RoundTrip(req)
	})
	if request(g, body, false).Code != 200 || r.events[0].Provider != "p1" {
		t.Fatal("network failure did not fall back")
	}
}
func TestOverallDeadline(t *testing.T) {
	g, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) {})
	g.Config.TimeoutSeconds = 1
	g.Client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		<-req.Context().Done()
		return nil, req.Context().Err()
	})
	start := time.Now()
	w := request(g, body, false)
	if w.Code != 504 || time.Since(start) > 2*time.Second {
		t.Fatalf("deadline not enforced: %d", w.Code)
	}
}
func TestUpstreamModelMappingAndUsageUnknown(t *testing.T) {
	g, r := fixture(t, func(w http.ResponseWriter, req *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["model"] != "upstream" {
			t.Error("model was not mapped")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"answer"}}]}`)
	})
	if request(g, body, false).Code != 200 || r.events[0].UsageKnown {
		t.Fatal("missing usage must be unknown")
	}
}
func TestProviderConfigurationInvalidatesCache(t *testing.T) {
	calls := 0
	g, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) { calls++; fmt.Fprint(w, completion) })
	request(g, body, true)
	g.Config.Providers[0].Model = "changed-model"
	request(g, body, true)
	if calls != 2 {
		t.Fatal("route change reused an obsolete cache entry")
	}
}
