package php

import "crypto/sha256"

func init() {
	RegisterGoPackage("go/crypto/sha256", "gopkg_sha256.go", map[string]any{
		"Sum224":    sha256.Sum224,
		"Sum256":    sha256.Sum256,
		"Size":      sha256.Size,
		"Size224":   sha256.Size224,
		"BlockSize": sha256.BlockSize,
	})
}
