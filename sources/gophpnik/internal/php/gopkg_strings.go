package php

import "strings"

func init() {
	RegisterGoPackage("go/strings", "gopkg_strings.go", map[string]any{
		"Clone":        strings.Clone,
		"Compare":      strings.Compare,
		"Contains":     strings.Contains,
		"ContainsAny":  strings.ContainsAny,
		"ContainsRune": strings.ContainsRune,
		"Count":        strings.Count,
		"Cut":          strings.Cut,
		"EqualFold":    strings.EqualFold,
		"Fields":       strings.Fields,
		"HasPrefix":    strings.HasPrefix,
		"HasSuffix":    strings.HasSuffix,
		"Index":        strings.Index,
		"IndexAny":     strings.IndexAny,
		"IndexByte":    strings.IndexByte,
		"IndexRune":    strings.IndexRune,
		"Join":         strings.Join,
		"LastIndex":    strings.LastIndex,
		"LastIndexAny": strings.LastIndexAny,
		"Repeat":       strings.Repeat,
		"Replace":      strings.Replace,
		"ReplaceAll":   strings.ReplaceAll,
		"Split":        strings.Split,
		"SplitAfter":   strings.SplitAfter,
		"SplitAfterN":  strings.SplitAfterN,
		"SplitN":       strings.SplitN,
		"ToLower":      strings.ToLower,
		"ToUpper":      strings.ToUpper,
		"Trim":         strings.Trim,
		"TrimLeft":     strings.TrimLeft,
		"TrimPrefix":   strings.TrimPrefix,
		"TrimRight":    strings.TrimRight,
		"TrimSpace":    strings.TrimSpace,
		"TrimSuffix":   strings.TrimSuffix,
	})
}
