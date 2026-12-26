package canonical

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

type documentSection struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// DocumentContentHash hashes the canonical representation shared by signatures and archives.
func DocumentContentHash(sections map[string]string, narrative string) string {
	keys := make([]string, 0, len(sections))
	for key := range sections {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	pairs := make([]documentSection, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, documentSection{Key: key, Value: sections[key]})
	}
	raw, _ := json.Marshal(struct {
		Sections  []documentSection `json:"sections"`
		Narrative string            `json:"narrative"`
	}{Sections: pairs, Narrative: narrative})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
