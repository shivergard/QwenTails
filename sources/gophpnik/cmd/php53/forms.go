package main

import (
	"fmt"
	"net/url"
	"php53/internal/php"
	"strings"
)

// Parse in wire order so repeated scalars overwrite and [] appends preserve order.
func formValues(encoded string) (php.Value, error) {
	out := php.NewArray()
	if encoded == "" {
		return out, nil
	}
	pairs := strings.Split(encoded, "&")
	if len(pairs) > 1000 {
		return out, fmt.Errorf("too many form fields")
	}
	for _, pair := range pairs {
		if pair == "" {
			continue
		}
		key, value, _ := strings.Cut(pair, "=")
		key, err := url.QueryUnescape(key)
		if err != nil {
			return out, err
		}
		value, err = url.QueryUnescape(value)
		if err != nil {
			return out, err
		}
		if key == "" {
			continue
		}
		base, tail, _ := strings.Cut(key, "[")
		base = strings.NewReplacer(".", "_", " ", "_").Replace(base)
		if base == "" {
			continue
		}
		keys := []string{base}
		if strings.Contains(key, "[") {
			tail = "[" + tail
			for tail != "" {
				if !strings.HasPrefix(tail, "[") {
					return out, fmt.Errorf("invalid bracket field")
				}
				end := strings.IndexByte(tail, ']')
				if end < 0 {
					return out, fmt.Errorf("unclosed bracket field")
				}
				keys = append(keys, tail[1:end])
				tail = tail[end+1:]
				if len(keys) > 16 {
					return out, fmt.Errorf("form nesting exceeds 16")
				}
			}
		}
		assignForm(&out, keys, php.String(value))
	}
	return out, nil
}
func assignForm(array *php.Value, keys []string, value php.Value) {
	if array.Kind != "array" {
		*array = php.NewArray()
	}
	key := php.String(keys[0])
	appendKey := keys[0] == ""
	if len(keys) == 1 {
		array.A.Set(key, value, appendKey)
		return
	}
	child := php.NewArray()
	if !appendKey {
		if current, ok := array.A.Get(key); ok && current.Kind == "array" {
			child = current
		}
	}
	assignForm(&child, keys[1:], value)
	array.A.Set(key, child, appendKey)
}
