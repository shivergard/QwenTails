package php

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DatabaseEntry preserves raw Bolt keys; terminal clients must escape them.
type DatabaseEntry struct {
	Key    string
	Bucket bool
}

type databaseViewStore interface {
	ViewList([]string) ([]DatabaseEntry, error)
	ViewRead([]string, string) ([]byte, error)
	ViewSave([]string, string, []byte, []byte) error
}

func (s *Session) DatabaseViewPath(path string) (string, error) {
	if path == "" {
		path = s.vm.functionDB
	}
	if path == "" {
		return "", fmt.Errorf("default function database is disabled; supply a database path")
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[2:])
	}
	path, err := filepath.Abs(s.vm.filePath(path))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("database path must be a regular file")
	}
	return filepath.EvalSymlinks(path)
}

func (s *Session) withViewedDatabase(path string, action func(databaseViewStore) error) error {
	path, err := s.DatabaseViewPath(path)
	if err != nil {
		return err
	}
	if err := s.vm.ctx.Err(); err != nil {
		return err
	}
	// Reuse a database opened with bolt_open in this process, avoiding a second
	// Bolt file lock. The read lock prevents bolt_close during a viewer operation.
	r := s.vm.sharedTasks.resources
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return fmt.Errorf("resource registry is closed")
	}
	d := r.databases[path]
	if d != nil {
		d.mu.RLock()
		if !d.closed {
			r.mu.Unlock()
			defer d.mu.RUnlock()
			store, ok := d.store.(databaseViewStore)
			if !ok {
				return fmt.Errorf("database viewing is unavailable on this platform")
			}
			return action(store)
		}
		d.mu.RUnlock()
	}
	r.mu.Unlock()
	// Standalone operations release the file lock immediately, allowing other
	// REPL sessions and stored-function saves while the viewer remains open.
	functionStoreMu.Lock()
	defer functionStoreMu.Unlock()
	db, err := openBoltStore(path)
	if err != nil {
		return err
	}
	defer db.Close()
	store, ok := db.(databaseViewStore)
	if !ok {
		return fmt.Errorf("database viewing is unavailable on this platform")
	}
	return action(store)
}

func (s *Session) DatabaseViewList(path string, buckets []string) (entries []DatabaseEntry, err error) {
	err = s.withViewedDatabase(path, func(db databaseViewStore) error {
		entries, err = db.ViewList(buckets)
		return err
	})
	return
}

func (s *Session) DatabaseViewRead(path string, buckets []string, key string) (value []byte, err error) {
	err = s.withViewedDatabase(path, func(db databaseViewStore) error {
		value, err = db.ViewRead(buckets, key)
		return err
	})
	return
}

func (s *Session) DatabaseViewSave(path string, buckets []string, key string, expected, value []byte) error {
	if len(value) > 8<<20 {
		return fmt.Errorf("value exceeds 8 MiB")
	}
	return s.withViewedDatabase(path, func(db databaseViewStore) error {
		return db.ViewSave(buckets, key, expected, value)
	})
}
