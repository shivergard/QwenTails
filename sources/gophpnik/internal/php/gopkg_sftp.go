package php

func init() {
	RegisterGoPackage("go/github.com/pkg/sftp", "gopkg_sftp.go", map[string]any{
		"NewClient":       builtinBinding("sftp_connect"),
		"ReadFile":        builtinBinding("sftp_read"),
		"WriteFile":       builtinBinding("sftp_write"),
		"Download":        builtinBinding("sftp_download"),
		"Upload":          builtinBinding("sftp_upload"),
		"ReadDir":         builtinBinding("sftp_list"),
		"Stat":            builtinBinding("sftp_stat"),
		"Mkdir":           builtinBinding("sftp_mkdir"),
		"Remove":          builtinBinding("sftp_remove"),
		"RemoveDirectory": builtinBinding("sftp_rmdir"),
		"Rename":          builtinBinding("sftp_rename"),
		"Close":           builtinBinding("sftp_close"),
	})
}
