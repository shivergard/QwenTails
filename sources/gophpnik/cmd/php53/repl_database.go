package main

import (
	"context"
	"fmt"
	"io"

	"php53/internal/boltview"
)

var runDatabaseViewer boltview.Runner = boltview.Run

func (w *replWorkspace) databasePathForView(path string) (string, error) {
	path, err := (*w.session).DatabaseViewPath(path)
	if err != nil {
		return "", err
	}
	if _, err = (*w.session).DatabaseViewList(path, nil); err != nil {
		return "", err
	}
	return path, nil
}

func (w *replWorkspace) requestDatabase(path string) error {
	if w.open {
		return fmt.Errorf("close the current editor before opening the database viewer")
	}
	path, err := w.databasePathForView(path)
	if err != nil {
		return err
	}
	w.databaseMode, w.databasePath, w.open = true, path, true
	return nil
}

func (w *replWorkspace) runDatabase(reader *replReader, out io.Writer) error {
	defer func() { w.open = false; w.databaseMode = false }()
	capture := &replCapture{}
	w.route.setCapture(capture)
	w.errorRoute.setCapture(capture)
	defer func() {
		w.route.setCapture(nil)
		w.errorRoute.setCapture(nil)
		if remaining := capture.drain(); remaining != "" {
			fmt.Fprint(out, remaining)
		}
	}()
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	return runDatabaseViewer(w.ctx, &replTokenInput{ctx: ctx, reader: reader}, out, boltview.Options{
		Path: w.databasePath, Open: w.databasePathForView, Interrupt: w.foreground.interrupt,
		List: func(path string, buckets []string) ([]boltview.Entry, error) {
			entries, err := (*w.session).DatabaseViewList(path, buckets)
			result := make([]boltview.Entry, len(entries))
			for i, e := range entries {
				result[i] = boltview.Entry{Key: e.Key, Bucket: e.Bucket}
			}
			return result, err
		},
		Read: func(path string, buckets []string, key string) ([]byte, error) {
			return (*w.session).DatabaseViewRead(path, buckets, key)
		},
		Save: func(path string, buckets []string, key string, expected, value []byte) error {
			return (*w.session).DatabaseViewSave(path, buckets, key, expected, value)
		},
	})
}
