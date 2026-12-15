package php

import "encoding/json"

func init() {
	RegisterGoPackage("go/encoding/json", "gopkg_json.go", map[string]any{
		"Valid":         json.Valid,
		"Marshal":       json.Marshal,
		"MarshalIndent": json.MarshalIndent,
		"Decode":        goJSONDecode,
	})
}

// Decode adapts json.Unmarshal to a value-returning signature.
func goJSONDecode(data []byte) (any, error) {
	var value any
	err := json.Unmarshal(data, &value)
	return value, err
}
