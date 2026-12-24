package config

import (
	"os"
	"strings"
)

// LoadInventoryManagers grants stock adjustments only to explicitly named
// doctor IDs. Missing configuration leaves the inventory read-only.
func LoadInventoryManagers() map[string]bool {
	managers := make(map[string]bool)
	for part := range strings.SplitSeq(os.Getenv("INVENTORY_MANAGER_IDS"), ",") {
		if id := strings.TrimSpace(part); id != "" {
			managers[id] = true
		}
	}
	return managers
}
