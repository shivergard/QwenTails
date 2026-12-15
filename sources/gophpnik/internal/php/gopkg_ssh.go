package php

func init() {
	RegisterGoPackage("go/golang.org/x/crypto/ssh", "gopkg_ssh.go", map[string]any{
		"Dial":  builtinBinding("ssh_connect"),
		"Exec":  builtinBinding("ssh_exec"),
		"Close": builtinBinding("ssh_close"),
	})
}
