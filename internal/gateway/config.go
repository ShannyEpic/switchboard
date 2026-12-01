package gateway

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
)

type Provider struct {
	Name             string  `json:"name"`
	BaseURL          string  `json:"base_url"`
	APIKeyEnv        string  `json:"api_key_env"`
	Model            string  `json:"model"`
	InputPerMillion  float64 `json:"input_per_million"`
	OutputPerMillion float64 `json:"output_per_million"`
}
type Config struct {
	Providers             []Provider `json:"providers"`
	Model                 string     `json:"model"`
	TimeoutSeconds        int        `json:"timeout_seconds"`
	AttemptTimeoutSeconds int        `json:"attempt_timeout_seconds"`
	Retries               int        `json:"retries"`
	RateLimitPerMinute    int        `json:"rate_limit_per_minute"`
	CacheTTLSeconds       int        `json:"cache_ttl_seconds"`
}

func LoadConfig(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	return c, c.Validate()
}
func (c Config) Validate() error {
	if len(c.Providers) == 0 || c.Model == "" {
		return fmt.Errorf("model and providers are required")
	}
	if c.TimeoutSeconds < 1 || c.AttemptTimeoutSeconds < 1 || c.Retries < 0 || c.Retries > 3 || c.RateLimitPerMinute < 1 || c.CacheTTLSeconds < 0 {
		return fmt.Errorf("invalid timeout, retries, rate limit or cache TTL")
	}
	names := map[string]bool{}
	for _, p := range c.Providers {
		u, e := url.Parse(p.BaseURL)
		if e != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("invalid URL for provider %s", p.Name)
		}
		if p.Name == "" || p.Model == "" || names[p.Name] || p.InputPerMillion < 0 || p.OutputPerMillion < 0 {
			return fmt.Errorf("invalid or duplicate provider %s", p.Name)
		}
		names[p.Name] = true
	}
	return nil
}
