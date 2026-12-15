package php

import "regexp"

func init() {
	RegisterGoPackage("go/regexp", "gopkg_regexp.go", map[string]any{
		"Match":       regexp.Match,
		"MatchString": regexp.MatchString,
		"QuoteMeta":   regexp.QuoteMeta,
	})
}
