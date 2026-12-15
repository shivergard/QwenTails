package php

import "bytes"

func init() {
	RegisterGoPackage("go/bytes", "gopkg_bytes.go", map[string]any{
		"Compare":      bytes.Compare,
		"Contains":     bytes.Contains,
		"ContainsAny":  bytes.ContainsAny,
		"ContainsRune": bytes.ContainsRune,
		"Count":        bytes.Count,
		"Cut":          bytes.Cut,
		"Equal":        bytes.Equal,
		"EqualFold":    bytes.EqualFold,
		"Fields":       bytes.Fields,
		"HasPrefix":    bytes.HasPrefix,
		"HasSuffix":    bytes.HasSuffix,
		"Index":        bytes.Index,
		"IndexAny":     bytes.IndexAny,
		"IndexByte":    bytes.IndexByte,
		"IndexRune":    bytes.IndexRune,
		"Join":         bytes.Join,
		"LastIndex":    bytes.LastIndex,
		"Repeat":       bytes.Repeat,
		"Replace":      bytes.Replace,
		"ReplaceAll":   bytes.ReplaceAll,
		"Split":        bytes.Split,
		"SplitAfter":   bytes.SplitAfter,
		"SplitAfterN":  bytes.SplitAfterN,
		"SplitN":       bytes.SplitN,
		"ToLower":      bytes.ToLower,
		"ToUpper":      bytes.ToUpper,
		"Trim":         bytes.Trim,
		"TrimLeft":     bytes.TrimLeft,
		"TrimPrefix":   bytes.TrimPrefix,
		"TrimRight":    bytes.TrimRight,
		"TrimSpace":    bytes.TrimSpace,
		"TrimSuffix":   bytes.TrimSuffix,
	})
}
