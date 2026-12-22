package biz

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const (
	documentDraft     = "DRAFT"
	documentGenerated = "GENERATED"
	documentSubmitted = "SUBMITTED"
	documentSigned    = "SIGNED"
	documentArchived  = "ARCHIVED"
	documentRevised   = "REVISED"
)

func normalizeDocumentSections(
	templateSections []string,
	input map[string]string,
) (map[string]string, error) {
	if len(templateSections) == 0 || len(input) != len(templateSections) {
		return nil, errno.ErrInvalidParam.WithMsg("document sections do not match template")
	}
	out := make(map[string]string, len(templateSections))
	total := 0
	for _, section := range templateSections {
		value, ok := input[section]
		if !ok {
			return nil, errno.ErrInvalidParam.WithMsg("missing document section")
		}
		value = strings.TrimSpace(value)
		if utf8.RuneCountInString(value) > 10000 {
			return nil, errno.ErrInvalidParam.WithMsg("document section too long")
		}
		total += utf8.RuneCountInString(value)
		out[section] = value
	}
	if total > 50000 {
		return nil, errno.ErrInvalidParam.WithMsg("document content too long")
	}
	for section := range input {
		if !slices.Contains(templateSections, section) {
			return nil, errno.ErrInvalidParam.WithMsg("unknown document section")
		}
	}
	return out, nil
}

func documentContentHash(sections map[string]string, narrative string) string {
	keys := make([]string, 0, len(sections))
	for key := range sections {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	type pair struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	payload := struct {
		Sections  []pair `json:"sections"`
		Narrative string `json:"narrative"`
	}{Narrative: narrative}
	for _, key := range keys {
		payload.Sections = append(payload.Sections, pair{Key: key, Value: sections[key]})
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func documentDeadlineStatus(dueAtMS, completedAtMS, nowMS int64) string {
	if completedAtMS > 0 {
		return "COMPLETED"
	}
	if nowMS > dueAtMS {
		return "OVERDUE"
	}
	return "PENDING"
}

func validateDocumentSignature(status string, currentVersion, expectedVersion int64) error {
	if currentVersion != expectedVersion {
		return errno.ErrSessionBusy.WithMsg("document version conflict")
	}
	switch status {
	case documentSigned:
		return nil
	case documentSubmitted:
		return nil
	default:
		return errno.ErrInvalidParam.WithMsg("document is not submitted for signature")
	}
}
