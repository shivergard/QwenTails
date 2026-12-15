package php

import "os"

func init() {
	RegisterGoPackage("go/os", "gopkg_os.go", map[string]any{
		"Getenv":    os.Getenv,
		"LookupEnv": os.LookupEnv,
		"Environ":   os.Environ,
		"Getwd":     os.Getwd,
		"ReadFile":  os.ReadFile,
		"WriteFile": os.WriteFile,
		"Readlink":  os.Readlink,
		"Hostname":  os.Hostname,
		"TempDir":   os.TempDir,
		"Mkdir":     os.Mkdir,
		"MkdirAll":  os.MkdirAll,
		"Remove":    os.Remove,
		"Rename":    os.Rename,
		"Chdir":     os.Chdir,
		"Setenv":    os.Setenv,
		"Unsetenv":  os.Unsetenv,
		"Getpid":    os.Getpid,
		"Getppid":   os.Getppid,
		"ExpandEnv": os.ExpandEnv,
	})
}
