//go:build js || wasip1 || plan9

package gman

import (
	"context"
	"fmt"
	"io"
)

func Run(context.Context, io.Reader, io.Writer, Options) (Result, error) {
	return Result{}, fmt.Errorf("GMan terminal editor is unavailable on this target")
}
