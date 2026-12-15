package php

import "fmt"

func init() {
	RegisterGoPackage("go/fmt", "gopkg_fmt.go", map[string]any{
		"Sprintf":  fmt.Sprintf,
		"Sprint":   fmt.Sprint,
		"Sprintln": fmt.Sprintln,
	})
}
