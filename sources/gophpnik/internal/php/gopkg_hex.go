package php

import "encoding/hex"

func init() {
	RegisterGoPackage("go/encoding/hex", "gopkg_hex.go", map[string]any{
		"DecodeString":   hex.DecodeString,
		"EncodeToString": hex.EncodeToString,
		"DecodedLen":     hex.DecodedLen,
		"EncodedLen":     hex.EncodedLen,
		"Dump":           hex.Dump,
	})
}
