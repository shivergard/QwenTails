package php

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"
)

const processSettingsBucket = "gophpnik.settings.v1"
const processTimeoutKey = "timeoutProcess"

// ProcessTimeout configures user inactivity in an interactive host. A zero
// TimeMs disables the timer. It is separate from PHP execution/network limits.
type ProcessTimeout struct {
	Type   string `json:"type"`
	TimeMs int64  `json:"time_ms"`
}

func normalizeProcessTimeout(kind string, ms int64) (ProcessTimeout, error) {
	if ms < 0 || ms > math.MaxInt64/int64(time.Millisecond) {
		return ProcessTimeout{}, fmt.Errorf("timeMs must be between 0 and %d", math.MaxInt64/int64(time.Millisecond))
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "s", "sound":
		kind = "sound"
	case "e", "exit":
		kind = "exit"
	case "p", "poweroff":
		kind = "poweroff"
	case "off", "none", "disabled":
		kind = "off"
	default:
		return ProcessTimeout{}, fmt.Errorf("type must be sound, exit, poweroff, or off")
	}
	if ms == 0 || kind == "off" {
		return ProcessTimeout{Type: "off"}, nil
	}
	return ProcessTimeout{Type: kind, TimeMs: ms}, nil
}

// LoadProcessTimeout reads the default BoltDB without creating a database or
// imposing any limit when the setting is absent. Hosts decide how to enforce it.
func LoadProcessTimeout(ctx context.Context) (ProcessTimeout, error) {
	setting := ProcessTimeout{Type: "off"}
	path, err := defaultFunctionDBPath()
	if err != nil || path == "" {
		return setting, err
	}
	err = withFunctionStore(ctx, path, false, func(db boltStore) error {
		raw, found, err := db.Get(processSettingsBucket, processTimeoutKey)
		if err != nil || !found {
			return err
		}
		var record struct {
			Version int `json:"version"`
			ProcessTimeout
		}
		if len(raw) > 1024 {
			return fmt.Errorf("timeoutProcess setting exceeds 1 KiB")
		}
		if err = json.Unmarshal([]byte(raw), &record); err != nil {
			return fmt.Errorf("invalid timeoutProcess setting: %w", err)
		}
		if record.Version != 1 {
			return fmt.Errorf("unsupported timeoutProcess setting version %d", record.Version)
		}
		setting, err = normalizeProcessTimeout(record.Type, record.TimeMs)
		return err
	})
	return setting, err
}

func (vm *VM) processTimeoutBuiltin(args []Value) (Value, error) {
	if args[0].Kind != "string" || args[1].Kind != "int" {
		return Value{}, fmt.Errorf("expected string type and integer timeMs")
	}
	setting, err := normalizeProcessTimeout(args[0].S, args[1].I)
	if err != nil {
		return Value{}, err
	}
	if vm.functionDB == "" {
		return Value{}, fmt.Errorf("default database is disabled or unavailable; set GOPHPNIK_FUNCTION_DB to a database path")
	}
	record := struct {
		Version int `json:"version"`
		ProcessTimeout
	}{1, setting}
	raw, err := json.Marshal(record)
	if err != nil {
		return Value{}, err
	}
	action := func(db boltStore) error {
		return db.Update([]boltOperation{{action: "put", bucket: processSettingsBucket, key: processTimeoutKey, value: string(raw)}})
	}
	err = vm.withProcessSettingsStore(action)
	if err != nil {
		return Value{}, err
	}
	if vm.processTimeout != nil {
		vm.processTimeout(setting)
	}
	return Bool(true), nil
}

// Reuse a pooled handle if PHP has opened the default database explicitly.
func (vm *VM) withProcessSettingsStore(action func(boltStore) error) error {
	if err := vm.ctx.Err(); err != nil {
		return err
	}
	path := vm.functionDB
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	r := vm.sharedTasks.resources
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return fmt.Errorf("resource registry is closed")
	}
	if d := r.databases[path]; d != nil {
		d.mu.RLock()
		if !d.closed {
			r.mu.Unlock()
			defer d.mu.RUnlock()
			return action(d.store)
		}
		d.mu.RUnlock()
	}
	r.mu.Unlock()
	return withFunctionStore(vm.ctx, vm.functionDB, true, action)
}
