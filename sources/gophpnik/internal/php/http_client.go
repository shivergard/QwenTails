package php

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func httpHeaders(value Value) (http.Header, error) {
	header := make(http.Header)
	if value.Kind == "" {
		return header, nil
	}
	if value.Kind != "array" || value.A == nil {
		return nil, fmt.Errorf("headers must be an associative array")
	}
	for _, entry := range value.A.Entries {
		if entry.Key.Kind != "string" || !validHeaderName(entry.Key.S) {
			return nil, fmt.Errorf("invalid HTTP header name")
		}
		values := []Value{entry.Value}
		if entry.Value.Kind == "array" {
			values = arrayValues(entry.Value)
		}
		for _, v := range values {
			if v.Kind != "string" || strings.ContainsAny(v.S, "\r\n\x00") {
				return nil, fmt.Errorf("header values must be strings without CR/LF/NUL")
			}
			header.Add(entry.Key.S, v.S)
		}
	}
	return header, nil
}
func responseValue(response *http.Response) Value {
	headers := NewArray()
	for key, values := range response.Header {
		list := NewArray()
		for _, v := range values {
			list.A.Set(Value{}, String(v), true)
		}
		headers.A.Set(String(strings.ToLower(key)), list, false)
	}
	return fields(field("status", Int(int64(response.StatusCode))), field("headers", headers), field("url", String(response.Request.URL.String())))
}
func (vm *VM) httpClientBuiltin(name string, args []Value) (Value, error) {
	method := "GET"
	urlIndex, optionsIndex := 0, 1
	if name == "http_request" {
		var err error
		method, err = requireText(args[0], "method")
		if err != nil {
			return Value{}, err
		}
		urlIndex, optionsIndex = 1, 2
	}
	if name == "http_download" {
		optionsIndex = 2
	}
	rawURL, err := requireText(args[urlIndex], "URL")
	if err != nil {
		return Value{}, err
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return Value{}, fmt.Errorf("expected http:// or https:// URL")
	}
	opts, err := readNetworkOptions(args, optionsIndex, "headers", "body", "timeout_ms", "max_bytes", "follow_redirects", "max_redirects", "ca_file", "server_name", "cert_file", "key_file", "proxy")
	if err != nil {
		return Value{}, err
	}
	body, err := opts.text("body", "")
	if err != nil {
		return Value{}, err
	}
	if len(body) > networkBufferLimit {
		return Value{}, fmt.Errorf("request body exceeds 64 MiB")
	}
	headers, err := httpHeaders(opts["headers"])
	if err != nil {
		return Value{}, err
	}
	follow, err := opts.boolean("follow_redirects", true)
	if err != nil {
		return Value{}, err
	}
	redirects, err := opts.number("max_redirects", 10, 0, 100)
	if err != nil {
		return Value{}, err
	}
	maxDefault, maxAllowed := int64(8<<20), int64(networkBufferLimit)
	if name == "http_download" {
		maxDefault, maxAllowed = 1<<30, 1<<40
	}
	maxBytes, err := opts.number("max_bytes", maxDefault, 1, maxAllowed)
	if err != nil {
		return Value{}, err
	}
	config, err := vm.tlsOptions(opts, false)
	if err != nil {
		return Value{}, err
	}
	ctx, cancel, err := opts.context(vm.ctx, 30000)
	if err != nil {
		return Value{}, err
	}
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, rawURL, strings.NewReader(body))
	if err != nil {
		return Value{}, err
	}
	request.Header = headers
	if host := headers.Get("Host"); host != "" {
		request.Host = host
		request.Header.Del("Host")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = config
	defer transport.CloseIdleConnections()
	proxy, err := opts.text("proxy", "")
	if err != nil {
		return Value{}, err
	}
	if _, exists := opts["proxy"]; exists {
		transport.Proxy = nil
		if proxy != "" {
			p, e := url.Parse(proxy)
			if e != nil || p.Host == "" || (p.Scheme != "http" && p.Scheme != "https") {
				return Value{}, fmt.Errorf("proxy must be an HTTP(S) URL or empty string")
			}
			transport.Proxy = http.ProxyURL(p)
		}
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !follow {
			return http.ErrUseLastResponse
		}
		if int64(len(via)) > redirects {
			return fmt.Errorf("HTTP redirect limit exceeded")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return fmt.Errorf("unsupported redirect scheme")
		}
		if len(via) > 0 && (req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme) {
			req.Header.Del("Authorization")
			req.Header.Del("Cookie")
			req.Header.Del("Proxy-Authorization")
		}
		return nil
	}}
	response, err := client.Do(request)
	if err != nil {
		return Value{}, err
	}
	defer response.Body.Close()
	result := responseValue(response)
	if name == "http_download" {
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return Value{}, fmt.Errorf("download returned HTTP %d", response.StatusCode)
		}
		local, err := requireText(args[1], "local path")
		if err != nil {
			return Value{}, err
		}
		local, err = vm.networkPath(local)
		if err != nil {
			return Value{}, err
		}
		file, err := os.CreateTemp(filepath.Dir(local), ".gophpnik-download-*")
		if err != nil {
			return Value{}, err
		}
		defer os.Remove(file.Name())
		defer file.Close()
		n, err := io.Copy(file, io.LimitReader(response.Body, maxBytes+1))
		if err != nil {
			return Value{}, err
		}
		if n > maxBytes {
			return Value{}, fmt.Errorf("response exceeds max_bytes")
		}
		if err = file.Close(); err != nil {
			return Value{}, err
		}
		if err = ctx.Err(); err != nil {
			return Value{}, err
		}
		if err = os.Rename(file.Name(), local); err != nil {
			return Value{}, err
		}
		result.A.Set(String("bytes"), Int(n), false)
	} else {
		data, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
		if err != nil {
			return Value{}, err
		}
		if int64(len(data)) > maxBytes {
			return Value{}, fmt.Errorf("response exceeds max_bytes")
		}
		result.A.Set(String("body"), String(string(data)), false)
	}
	return result, nil
}
