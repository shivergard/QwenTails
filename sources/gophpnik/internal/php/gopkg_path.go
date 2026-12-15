package php

import "path"

func init() {
	RegisterGoPackage("go/path", "gopkg_path.go", map[string]any{
		"Base":  path.Base,
		"Clean": path.Clean,
		"Dir":   path.Dir,
		"Ext":   path.Ext,
		"IsAbs": path.IsAbs,
		"Join":  path.Join,
		"Match": path.Match,
		"Split": path.Split,
	})
}
