// Package llm talks to any OpenAI-compatible chat endpoint. The default is a
// local Ollama server, which is free and runs on Linux, Windows and macOS;
// llama.cpp's server, LM Studio and vLLM work the same way.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

// Config selects the model endpoint.
type Config struct {
	BaseURL string // e.g. http://localhost:11434/v1
	Model   string // e.g. qwen2.5:7b
	APIKey  string // optional; local servers ignore it
	Timeout time.Duration
}

// DefaultConfig reads DRUMBRAIN_LLM_URL, DRUMBRAIN_MODEL and DRUMBRAIN_API_KEY.
func DefaultConfig() Config {
	c := Config{BaseURL: "http://localhost:11434/v1", Model: "qwen2.5:7b", Timeout: 120 * time.Second}
	if v := os.Getenv("DRUMBRAIN_LLM_URL"); v != "" {
		c.BaseURL = v
	}
	if v := os.Getenv("DRUMBRAIN_MODEL"); v != "" {
		c.Model = v
	}
	c.APIKey = os.Getenv("DRUMBRAIN_API_KEY")
	return c
}

// Message is one chat message.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Client is safe for concurrent use.
type Client struct {
	cfg  Config
	http *http.Client
	// noSchema is set once the server has refused a JSON schema, so later
	// calls go straight to plain JSON mode.
	noSchema atomic.Bool
}

// New creates a client.
func New(cfg Config) *Client {
	if cfg.Timeout == 0 {
		cfg.Timeout = 120 * time.Second
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

// Config returns the client's settings.
func (c *Client) Config() Config { return c.cfg }

func (c *Client) req(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+path, rd)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	if c.cfg.APIKey != "" {
		r.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	return c.http.Do(r)
}

// Status checks that the server is up and the model is installed.
func (c *Client) Status(ctx context.Context) (ok bool, detail string) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	resp, err := c.req(ctx, http.MethodGet, "/models", nil)
	if err != nil {
		return false, fmt.Sprintf("no language model server at %s (install Ollama from ollama.com and run: ollama pull %s)", c.cfg.BaseURL, c.cfg.Model)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("model server answered %s", resp.Status)
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return true, "connected"
	}
	for _, m := range out.Data {
		if m.ID == c.cfg.Model || strings.TrimSuffix(m.ID, ":latest") == c.cfg.Model {
			return true, "using " + c.cfg.Model
		}
	}
	if len(out.Data) == 0 {
		return false, fmt.Sprintf("the model server has no models yet; run: ollama pull %s", c.cfg.Model)
	}
	return false, fmt.Sprintf("model %s is not installed; run: ollama pull %s (or pick one of: %s)", c.cfg.Model, c.cfg.Model, modelList(out.Data))
}

func modelList(d []struct {
	ID string `json:"id"`
}) string {
	var ids []string
	for i, m := range d {
		if i == 6 {
			ids = append(ids, "...")
			break
		}
		ids = append(ids, m.ID)
	}
	return strings.Join(ids, ", ")
}

var thinkRE = regexp.MustCompile(`(?s)<think>.*?</think>`)

// Chat sends messages and returns the assistant's text. With jsonMode the
// server is asked for a JSON object (supported by Ollama, llama.cpp, vLLM).
func (c *Client) Chat(ctx context.Context, msgs []Message, jsonMode bool) (string, error) {
	var format any
	if jsonMode {
		format = map[string]string{"type": "json_object"}
	}
	return c.chat(ctx, msgs, format)
}

// ChatSchema asks for JSON that follows schema. Servers that support it
// (Ollama, llama.cpp, LM Studio, vLLM) then can only produce valid values,
// which keeps small models on track. Servers that refuse it get plain JSON mode.
func (c *Client) ChatSchema(ctx context.Context, msgs []Message, name string, schema any) (string, error) {
	if !c.noSchema.Load() {
		format := map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": name, "schema": schema, "strict": true}}
		out, err := c.chat(ctx, msgs, format)
		var se *statusError
		if err == nil || !errors.As(err, &se) || (se.code != http.StatusBadRequest && se.code != http.StatusUnprocessableEntity) {
			return out, err
		}
		c.noSchema.Store(true)
	}
	return c.Chat(ctx, msgs, true)
}

type statusError struct {
	code int
	msg  string
}

func (e *statusError) Error() string { return e.msg }

func (c *Client) chat(ctx context.Context, msgs []Message, format any) (string, error) {
	body := map[string]any{
		"model":       c.cfg.Model,
		"messages":    msgs,
		"temperature": 0.3,
		"stream":      false,
		// Answers are a few hundred tokens. The cap stops a model that runs
		// away (e.g. endless whitespace under a JSON grammar) within seconds.
		"max_tokens": 1200,
	}
	if format != nil {
		body["response_format"] = format
	}
	resp, err := c.req(ctx, http.MethodPost, "/chat/completions", body)
	if err != nil {
		return "", fmt.Errorf("could not reach the language model: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity {
		return "", &statusError{code: resp.StatusCode, msg: fmt.Sprintf("language model error %s: %s", resp.Status, strings.TrimSpace(string(data)))}
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("language model error %s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	var out struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("unexpected reply from the language model: %w", err)
	}
	if len(out.Choices) == 0 {
		return "", errors.New("the language model returned no answer")
	}
	text := thinkRE.ReplaceAllString(out.Choices[0].Message.Content, "")
	return strings.TrimSpace(text), nil
}

// ExtractJSON pulls the first JSON object out of text that may be wrapped in
// prose or code fences.
func ExtractJSON(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	start := strings.IndexByte(s, '{')
	if start < 0 {
		return ""
	}
	depth, inStr, esc := 0, false, false
	for i := start; i < len(s); i++ {
		ch := s[i]
		switch {
		case esc:
			esc = false
		case ch == '\\' && inStr:
			esc = true
		case ch == '"':
			inStr = !inStr
		case inStr:
		case ch == '{':
			depth++
		case ch == '}':
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return ""
}
