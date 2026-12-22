// Package envfile provides a zero-dependency .env file loader.
// Existing environment variables always take precedence; missing files are ignored.
package envfile

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Load reads KEY=value lines from path (or ./.env when empty) and sets any
// environment variables that are not already defined.
func Load(path string) error {
	if path == "" {
		dir, err := os.Getwd()
		if err != nil {
			dir = "."
		}
		path = filepath.Join(dir, ".env")
	}
	f, err := os.Open(filepath.Clean(path)) //nolint:gosec // G304: explicit local .env file path provided by CLI/test caller.
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("envfile: open %s: %w", path, err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		if key == "" {
			continue
		}
		val := strings.TrimSpace(line[eq+1:])
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("envfile: read %s (line %d): %w", path, lineNo, err)
	}
	return nil
}

// Default returns the value of key if set (even if empty), otherwise fallback.
func Default(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}
