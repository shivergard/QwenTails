package php

import (
	"image"
	"reflect"
)

func init() {
	RegisterGoPackage("go/image", "gopkg_image.go", map[string]any{
		"Point":     reflect.TypeOf(image.Point{}),
		"Rectangle": reflect.TypeOf(image.Rectangle{}),
		"Pt":        image.Pt,
		"Rect":      image.Rect,
	})
}
