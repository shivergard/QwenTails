package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type replSaveConfig struct {
	Directory string `json:"save_directory"`
	Filename  string `json:"save_filename"`
	AutoSave  bool   `json:"auto_save"`
}

func loadREPLConfig() (*replSaveConfig, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil
	} // A home directory is optional for the CLI.
	path := filepath.Join(home, ".gophpnik.json")
	config, err := readREPLConfig(path, home)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return config, nil
}

func readREPLConfig(path, home string) (*replSaveConfig, error) {
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var config struct {
		REPL *replSaveConfig `json:"repl"`
	}
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&config); err != nil {
		return nil, err
	}
	var extra any
	if err = decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("expected one JSON object")
	}
	c := config.REPL
	if c == nil {
		return nil, nil
	}
	if c.Directory == "" {
		c.Directory = "~/GoPHPnik/repl"
	}
	if c.Filename == "" {
		c.Filename = "repl-{timestamp}.php"
	}
	if c.Directory == "~" {
		c.Directory = home
	} else if strings.HasPrefix(c.Directory, "~/") || strings.HasPrefix(c.Directory, "~\\") {
		c.Directory = filepath.Join(home, c.Directory[2:])
	} else if strings.HasPrefix(c.Directory, "~") {
		return nil, fmt.Errorf("save_directory supports ~ or ~/path, not ~user")
	}
	if !filepath.IsAbs(c.Directory) {
		c.Directory = filepath.Join(home, c.Directory)
	}
	if strings.ContainsRune(c.Directory, 0) {
		return nil, fmt.Errorf("save_directory contains NUL")
	}
	if c.Filename == "." || c.Filename == ".." || strings.TrimSpace(c.Filename) != c.Filename || strings.ContainsAny(c.Filename, "/\\\x00\r\n") {
		return nil, fmt.Errorf("save_filename must be a filename without directory separators or control characters")
	}
	if strings.ContainsAny(c.nameAt(time.Now()), "{}") {
		return nil, fmt.Errorf("save_filename supports only {date}, {time}, and {timestamp} placeholders")
	}
	return c, nil
}

func (c *replSaveConfig) nameAt(now time.Time) string {
	return strings.NewReplacer("{date}", now.Format("2006-01-02"), "{time}", now.Format("15-04-05"), "{timestamp}", now.Format("2006-01-02_15-04-05.000000000")).Replace(c.Filename)
}

func (c *replSaveConfig) pathAt(now time.Time) string {
	return filepath.Join(c.Directory, c.nameAt(now))
}
