// Package gman embeds the GMan pane editor for GoPHPnik sessions. The editor
// layout and line-editing helpers are adapted from ../gman/internal/editor.
// This integration uses an in-memory session and an unregistered cwd workspace.
package gman

import (
	"context"
	"io"
)

type Reply struct {
	Source string
	Status string
	Err    error
	Close  bool
}

type FileBuffer struct {
	Path, Text, Saved string
	Visible           bool
}

type Options struct {
	FunctionName string
	File         FileBuffer
	Directory    string
	Source       string
	Draft        string
	Command      string
	History      []string
	Complete     func(string) bool
	Execute      func(string) Reply
	Apply        func(string) Reply
	Drain        func() string
	Interrupt    func()
}

type Result struct {
	File    FileBuffer
	Draft   string
	Command string
}

type Runner func(context.Context, io.Reader, io.Writer, Options) (Result, error)
