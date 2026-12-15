package php

func init() {
	RegisterGoPackage("go/net", "gopkg_net.go", map[string]any{
		"Dial":        builtinBinding("socket_connect"),
		"Listen":      builtinBinding("socket_listen"),
		"Accept":      builtinBinding("socket_accept"),
		"Read":        builtinBinding("socket_read"),
		"Write":       builtinBinding("socket_write"),
		"ReceiveFrom": builtinBinding("socket_receive_from"),
		"SendTo":      builtinBinding("socket_send_to"),
		"Address":     builtinBinding("socket_address"),
		"Close":       builtinBinding("socket_close"),
	})
}
