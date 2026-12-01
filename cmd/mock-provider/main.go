// mock-provider is deterministic test infrastructure. It never calls an LLM.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	m.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if os.Getenv("MOCK_FAIL") == "true" {
			http.Error(w, "simulated outage", 503)
			return
		}
		delay, _ := strconv.Atoi(os.Getenv("MOCK_DELAY_MS"))
		select {
		case <-r.Context().Done():
			return
		case <-time.After(time.Duration(delay) * time.Millisecond):
		}
		var req struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		text := "Switchboard routed this request successfully. This is a deterministic mock response, not an AI-generated answer."
		usage := map[string]int{"prompt_tokens": 24, "completion_tokens": 20, "total_tokens": 44}
		base := map[string]any{"id": "chatcmpl-demo", "created": time.Now().Unix(), "model": req.Model}
		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, word := range strings.Split(text, " ") {
				base["object"] = "chat.completion.chunk"
				base["choices"] = []any{map[string]any{"index": 0, "delta": map[string]string{"content": word + " "}, "finish_reason": nil}}
				b, _ := json.Marshal(base)
				fmt.Fprintf(w, "data: %s\n\n", b)
				http.NewResponseController(w).Flush()
			}
			base["choices"] = []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}}
			b, _ := json.Marshal(base)
			fmt.Fprintf(w, "data: %s\n\n", b)
			base["choices"] = []any{}
			base["usage"] = usage
			b, _ = json.Marshal(base)
			fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
			http.NewResponseController(w).Flush()
			return
		}
		base["object"] = "chat.completion"
		base["choices"] = []any{map[string]any{"index": 0, "message": map[string]string{"role": "assistant", "content": text}, "finish_reason": "stop"}}
		base["usage"] = usage
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(base)
	})
	s := http.Server{Addr: ":9090", Handler: m, ReadHeaderTimeout: 5 * time.Second}
	if err := s.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
