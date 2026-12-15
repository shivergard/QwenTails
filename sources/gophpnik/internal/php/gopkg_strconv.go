package php

import "strconv"

func init() {
	RegisterGoPackage("go/strconv", "gopkg_strconv.go", map[string]any{
		"AppendBool":     strconv.AppendBool,
		"AppendFloat":    strconv.AppendFloat,
		"AppendInt":      strconv.AppendInt,
		"AppendQuote":    strconv.AppendQuote,
		"AppendUint":     strconv.AppendUint,
		"Atoi":           strconv.Atoi,
		"CanBackquote":   strconv.CanBackquote,
		"FormatBool":     strconv.FormatBool,
		"FormatFloat":    strconv.FormatFloat,
		"FormatInt":      strconv.FormatInt,
		"FormatUint":     strconv.FormatUint,
		"Itoa":           strconv.Itoa,
		"ParseBool":      strconv.ParseBool,
		"ParseFloat":     strconv.ParseFloat,
		"ParseInt":       strconv.ParseInt,
		"ParseUint":      strconv.ParseUint,
		"Quote":          strconv.Quote,
		"QuoteToASCII":   strconv.QuoteToASCII,
		"QuoteToGraphic": strconv.QuoteToGraphic,
		"Unquote":        strconv.Unquote,
	})
}
