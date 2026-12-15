package php

import "path/filepath"

func init() {
	RegisterGoPackage("go/path/filepath", "gopkg_filepath.go", map[string]any{
		"Abs":          filepath.Abs,
		"Base":         filepath.Base,
		"Clean":        filepath.Clean,
		"Dir":          filepath.Dir,
		"EvalSymlinks": filepath.EvalSymlinks,
		"Ext":          filepath.Ext,
		"FromSlash":    filepath.FromSlash,
		"Glob":         filepath.Glob,
		"IsAbs":        filepath.IsAbs,
		"Join":         filepath.Join,
		"Match":        filepath.Match,
		"Rel":          filepath.Rel,
		"Split":        filepath.Split,
		"SplitList":    filepath.SplitList,
		"ToSlash":      filepath.ToSlash,
		"VolumeName":   filepath.VolumeName,
		"Separator":    string(filepath.Separator),
	})
}
