package php

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
)

// updated_at is the local completion/receipt time, not the server's creation time.
func updatedResponse(response string) Value {
	return fields(field("response", String(response)), field("updated_at", Int(time.Now().UnixMilli())))
}

func commandResponse(stdout, stderr string, status int) Value {
	result := updatedResponse(stdout)
	// Keep stdout for compatibility with the original SSH API.
	result.A.Set(String("stdout"), String(stdout), false)
	result.A.Set(String("stderr"), String(stderr), false)
	result.A.Set(String("exit_status"), Int(int64(status)), false)
	return result
}

func (vm *VM) llmPrompt(args []Value) (Value, error) {
	prompt, err := requireText(args[0], "prompt")
	if err != nil {
		return Value{}, err
	}
	opts, err := readNetworkOptions(args, 1, "base_url", "model", "system", "api_key", "temperature", "max_tokens", "timeout_ms", "max_bytes", "ca_file", "server_name", "cert_file", "key_file", "proxy")
	if err != nil {
		return Value{}, err
	}
	base, err := opts.text("base_url", "http://127.0.0.1:1234/v1")
	if err != nil {
		return Value{}, err
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return Value{}, fmt.Errorf("base_url must be an HTTP(S) API base URL without credentials, query or fragment")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path == "" {
		u.Path = "/v1"
	}
	u.Path += "/chat/completions"
	u.RawPath = ""
	model, err := opts.text("model", "")
	if err != nil || strings.TrimSpace(model) == "" {
		return Value{}, fmt.Errorf("model must be a nonempty string (use the model identifier shown by your LLM server)")
	}
	system, err := opts.text("system", "")
	if err != nil {
		return Value{}, err
	}
	key, err := opts.text("api_key", "")
	if err != nil {
		return Value{}, err
	}
	if len(prompt)+len(system) > networkBufferLimit {
		return Value{}, fmt.Errorf("prompt and system exceed 64 MiB")
	}
	messages := []map[string]string{}
	if system != "" {
		messages = append(messages, map[string]string{"role": "system", "content": system})
	}
	messages = append(messages, map[string]string{"role": "user", "content": prompt})
	payload := map[string]any{"model": model, "messages": messages, "stream": false}
	if v, ok := opts["temperature"]; ok {
		if v.Kind != "int" && v.Kind != "float" {
			return Value{}, fmt.Errorf("temperature must be a number between 0 and 2")
		}
		n := v.F
		if v.Kind == "int" {
			n = float64(v.I)
		}
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 2 {
			return Value{}, fmt.Errorf("temperature must be a number between 0 and 2")
		}
		payload["temperature"] = n
	}
	if _, ok := opts["max_tokens"]; ok {
		n, e := opts.number("max_tokens", 1024, 1, 1<<30)
		if e != nil {
			return Value{}, e
		}
		payload["max_tokens"] = n
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Value{}, err
	}
	headers := fields(field("Content-Type", String("application/json")))
	if key != "" {
		headers.A.Set(String("Authorization"), String("Bearer "+key), false)
	}
	httpOpts := fields(field("headers", headers), field("body", String(string(body))), field("timeout_ms", Int(120000)), field("follow_redirects", Bool(false)))
	for _, name := range []string{"timeout_ms", "max_bytes", "ca_file", "server_name", "cert_file", "key_file", "proxy"} {
		if v, ok := opts[name]; ok {
			httpOpts.A.Set(String(name), v, false)
		}
	}
	r, err := vm.httpClientBuiltin("http_request", []Value{String("POST"), String(u.String()), httpOpts})
	if err != nil {
		return Value{}, err
	}
	status, _ := r.A.Get(String("status"))
	if status.I < 200 || status.I >= 300 {
		return Value{}, fmt.Errorf("LLM server returned HTTP %d", status.I)
	}
	data, _ := r.A.Get(String("body"))
	var completion struct {
		Choices []struct {
			Message struct {
				Content *string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal([]byte(data.S), &completion); err != nil {
		return Value{}, fmt.Errorf("invalid LLM JSON response: %w", err)
	}
	if len(completion.Error) > 0 && string(completion.Error) != "null" {
		return Value{}, fmt.Errorf("LLM server returned an error object")
	}
	if len(completion.Choices) == 0 || completion.Choices[0].Message.Content == nil {
		return Value{}, fmt.Errorf("LLM response must contain choices[0].message.content as a string")
	}
	return updatedResponse(*completion.Choices[0].Message.Content), nil
}
