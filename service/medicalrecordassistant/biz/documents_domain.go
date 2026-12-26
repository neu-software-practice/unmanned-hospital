package biz

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/canonical"
)

const (
	documentDraft     = "DRAFT"
	documentGenerated = "GENERATED"
	documentQcBlocked = "QC_BLOCKED"
	documentReady     = "READY_TO_SUBMIT"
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
	return canonical.DocumentContentHash(sections, narrative)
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
