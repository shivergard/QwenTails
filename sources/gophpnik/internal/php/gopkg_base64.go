package php

import "encoding/base64"

func init() {
	RegisterGoPackage("go/encoding/base64", "gopkg_base64.go", map[string]any{
		"EncodeToString":       base64.StdEncoding.EncodeToString,
		"DecodeString":         base64.StdEncoding.DecodeString,
		"EncodedLen":           base64.StdEncoding.EncodedLen,
		"DecodedLen":           base64.StdEncoding.DecodedLen,
		"RawURLEncodeToString": base64.RawURLEncoding.EncodeToString,
		"RawURLDecodeString":   base64.RawURLEncoding.DecodeString,
	})
}
