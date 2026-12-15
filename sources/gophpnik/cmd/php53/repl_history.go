package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Each submitted line is appended separately: closing the shell does not need
// to rewrite history, and simultaneous shells do not overwrite each other.
type replHistory struct {
	entries []string
	path    string
}

func defaultREPLHistoryPath() (string, error) {
	if path := os.Getenv("PHP53_HISTORY_FILE"); path != "" {
		return path, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "php53", "repl-history.jsonl"), nil
}

func loadREPLHistory(path string) (*replHistory, error) {
	h := &replHistory{path: path}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return h, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	// JSON escaping can expand a 1 MiB input line to six times its size.
	scanner.Buffer(make([]byte, 4096), 8<<20)
	corrupt := false
	for scanner.Scan() {
		var line string
		if json.Unmarshal(scanner.Bytes(), &line) != nil || len(line) > 1<<20 {
			corrupt = true
			continue
		}
		h.entries = append(h.entries, line)
	}
	if err := scanner.Err(); err != nil {
		return h, err
	}
	if corrupt {
		return h, fmt.Errorf("ignored malformed history records")
	}
	return h, nil
}

func (h *replHistory) add(line string) error {
	if h == nil || strings.TrimSpace(line) == "" {
		return nil
	}
	switch strings.TrimSpace(line) {
	case ":quit", ":exit":
		return nil
	}
	h.entries = append(h.entries, line)
	if h.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(h.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(line)
	data = append(data, '\n')
	n, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	return closeErr
}
