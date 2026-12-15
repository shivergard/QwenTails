//go:build !js && !wasip1 && !plan9

package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/charmbracelet/x/term"
	"php53/internal/boltview"
	"php53/internal/gman"
)

func init() {
	runDatabaseViewer = func(ctx context.Context, in io.Reader, out io.Writer, options boltview.Options) error {
		state, err := term.MakeRaw(os.Stdin.Fd())
		if err != nil {
			return fmt.Errorf("enter terminal raw mode: %w", err)
		}
		defer term.Restore(os.Stdin.Fd(), state)
		return boltview.Run(ctx, in, out, options)
	}
	runGMan = func(ctx context.Context, in io.Reader, out io.Writer, options gman.Options) (gman.Result, error) {
		// The token reader is not an *os.File, so Bubble Tea cannot put it in raw
		// mode itself. Restore the original REPL mode after leaving the editor.
		state, err := term.MakeRaw(os.Stdin.Fd())
		if err != nil {
			return gman.Result{}, fmt.Errorf("enter terminal raw mode: %w", err)
		}
		defer term.Restore(os.Stdin.Fd(), state)
		return gman.Run(ctx, in, out, options)
	}
}
