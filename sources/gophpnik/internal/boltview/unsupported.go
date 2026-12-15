//go:build js || wasip1 || plan9

package boltview

import (
	"context"
	"fmt"
	"io"
)

func Run(context.Context, io.Reader, io.Writer, Options) error {
	return fmt.Errorf("BoltDB terminal viewer is unavailable on this target")
}
