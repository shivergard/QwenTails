// Package boltview provides the embedded BoltDB browser and value editor.
package boltview

import (
	"context"
	"io"
)

type Entry struct {
	Key    string
	Bucket bool
}

type Options struct {
	Path      string
	Open      func(string) (string, error)
	List      func(string, []string) ([]Entry, error)
	Read      func(string, []string, string) ([]byte, error)
	Save      func(string, []string, string, []byte, []byte) error
	Interrupt func()
}

type Runner func(context.Context, io.Reader, io.Writer, Options) error
