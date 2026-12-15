package php

func init() {
	RegisterGoPackage("go/crypto/tls", "gopkg_tls.go", map[string]any{
		"Dial":   builtinBinding("tls_connect"),
		"Listen": builtinBinding("tls_listen"),
	})
}
