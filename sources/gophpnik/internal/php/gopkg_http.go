package php

func init() {
	RegisterGoPackage("go/net/http", "gopkg_http.go", map[string]any{
		"Get":      builtinBinding("http_get"),
		"Request":  builtinBinding("http_request"),
		"Download": builtinBinding("http_download"),
	})
}
