// Package fault injects controlled process crashes (SIGKILL) at registered chaos points
// configured via FAULT_POINTS. When FAULT_POINTS is empty, Point is a zero-I/O no-op.
package fault

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	defaultMarkerDir = "/var/run/fault"
	onceSuffix       = ":once"
)

var registered = map[string]struct{}{
	"pharmacy.after_dispense_tx":  {},
	"pharmacy.after_outbox_write": {},
	"billing.after_order_tx":      {},
	"billing.after_charge_call":   {},
	"billing.after_refund_tx":     {},
	"consult.after_state_write":   {},
	"record.after_event_commit":   {},
}

type pointMode uint8

const (
	modeSignal pointMode = iota + 1
	modeOnce
)

// Option overrides signal or marker directory behavior in tests.
type Option func(*settings)

type settings struct {
	kill func()
	dir  string
}

// WithKill replaces the SIGKILL trigger (for unit tests).
func WithKill(fn func()) Option {
	return func(s *settings) {
		if fn != nil {
			s.kill = fn
		}
	}
}

// WithMarkerDir replaces the :once marker directory (for unit tests).
func WithMarkerDir(dir string) Option {
	return func(s *settings) {
		if dir != "" {
			s.dir = dir
		}
	}
}

type runtimeState struct {
	enabled map[string]pointMode
	kill    func()
	dir     string
}

var (
	mu      sync.Mutex
	current runtimeState
)

// Init replaces active fault points parsed from raw (comma-separated, optional :once suffix).
// Unknown names, empty entries, or duplicates return an error without mutating active state.
func Init(raw string, opts ...Option) error {
	cfg := settings{kill: killProcess, dir: defaultMarkerDir}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	enabled, err := parsePoints(raw)
	if err != nil {
		return err
	}
	mu.Lock()
	current = runtimeState{enabled: enabled, kill: cfg.kill, dir: cfg.dir}
	mu.Unlock()
	return nil
}

// Point triggers SIGKILL if name is currently enabled.
func Point(ctx context.Context, name string) {
	mu.Lock()
	mode := current.enabled[name]
	kill := current.kill
	dir := current.dir
	mu.Unlock()
	switch mode {
	case modeSignal:
		if kill != nil {
			kill()
		}
	case modeOnce:
		signalOnce(dir, name, kill)
	default:
		return
	}
	_ = ctx
}

func parsePoints(raw string) (map[string]pointMode, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]pointMode{}, nil
	}
	parts := strings.Split(raw, ",")
	enabled := make(map[string]pointMode, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			return nil, fmt.Errorf("fault: invalid point %q", item)
		}
		name, mode, err := classify(item)
		if err != nil {
			return nil, err
		}
		if _, exists := enabled[name]; exists {
			return nil, fmt.Errorf("fault: duplicate point %q", name)
		}
		enabled[name] = mode
	}
	return enabled, nil
}

func classify(item string) (string, pointMode, error) {
	name := item
	mode := modeSignal
	if strings.HasSuffix(name, onceSuffix) {
		name = strings.TrimSuffix(name, onceSuffix)
		mode = modeOnce
	}
	if _, ok := registered[name]; !ok {
		return "", 0, fmt.Errorf("fault: invalid point %q", item)
	}
	return name, mode, nil
}

func signalOnce(dir, name string, kill func()) {
	if kill == nil {
		return
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return
	}
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: path is marker dir + allowlisted fault point name.
	if err != nil {
		return
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(path) //nolint:gosec // G703: marker dir + allowlisted name.
		return
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path) //nolint:gosec // G703: marker dir + allowlisted name.
		return
	}
	kill()
}

func killProcess() {
	process, err := os.FindProcess(os.Getpid())
	if err != nil {
		return
	}
	_ = process.Kill()
}
