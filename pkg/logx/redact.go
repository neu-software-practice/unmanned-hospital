package logx

import (
	"log/slog"
	"strings"
)

const fullyRedacted = "***"

type fieldClass int

const (
	classNone fieldClass = iota
	classFull
	classCard
	classPhone
	classID
)

var (
	fullFragments  = []string{"secret", "password", "token", "signature", "api_key", "jwt", "authorization"}
	cardFragments  = []string{"card_no", "bank_card"}
	phoneFragments = []string{"phone", "mobile"}
	idFragments    = []string{"id_card"}
)

func classOf(key string) fieldClass {
	folded := strings.ToLower(key)
	switch {
	case containsAny(folded, fullFragments):
		return classFull
	case containsAny(folded, cardFragments):
		return classCard
	case containsAny(folded, phoneFragments):
		return classPhone
	case containsAny(folded, idFragments):
		return classID
	default:
		return classNone
	}
}

func containsAny(s string, parts []string) bool {
	for _, part := range parts {
		if strings.Contains(s, part) {
			return true
		}
	}
	return false
}

func redactAttr(a slog.Attr) slog.Attr {
	class := classOf(a.Key)
	if class == classFull {
		return slog.String(a.Key, fullyRedacted)
	}
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		if class != classNone {
			return slog.String(a.Key, fullyRedacted)
		}
		members := v.Group()
		redacted := make([]slog.Attr, len(members))
		for i, member := range members {
			redacted[i] = redactAttr(member)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(redacted...)}
	}
	switch class {
	case classCard:
		return slog.String(a.Key, maskKeep(v.String(), 6, 4))
	case classPhone:
		return slog.String(a.Key, maskKeep(v.String(), 3, 4))
	case classID:
		return slog.String(a.Key, maskKeep(v.String(), 1, 1))
	}
	if text, ok := textForScan(v); ok {
		return slog.String(a.Key, scanDigits(text))
	}
	return slog.Attr{Key: a.Key, Value: v}
}

func textForScan(v slog.Value) (string, bool) {
	switch v.Kind() {
	case slog.KindString:
		return v.String(), true
	case slog.KindAny:
		err, ok := v.Any().(error)
		if !ok {
			return "", false
		}
		if err == nil {
			return "", true
		}
		return err.Error(), true
	default:
		return "", false
	}
}

func maskKeep(s string, head, tail int) string {
	rs := []rune(s)
	if len(rs) < head+tail {
		return fullyRedacted
	}
	stars := len(rs) - head - tail
	var b strings.Builder
	b.Grow(len(s))
	b.WriteString(string(rs[:head]))
	for range stars {
		b.WriteByte('*')
	}
	b.WriteString(string(rs[len(rs)-tail:]))
	return b.String()
}

func scanDigits(s string) string {
	var b strings.Builder
	changed := false
	for i := 0; i < len(s); {
		if s[i] < '0' || s[i] > '9' {
			if changed {
				b.WriteByte(s[i])
			}
			i++
			continue
		}
		j := i + 1
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		run := s[i:j]
		masked, ok := maskDigitRun(run)
		if !ok {
			if changed {
				b.WriteString(run)
			}
			i = j
			continue
		}
		if !changed {
			b.Grow(len(s))
			b.WriteString(s[:i])
			changed = true
		}
		b.WriteString(masked)
		i = j
	}
	if !changed {
		return s
	}
	return b.String()
}

func maskDigitRun(run string) (string, bool) {
	n := len(run)
	switch {
	case n >= 13 && n <= 19:
		return maskKeep(run, 6, 4), true
	case n == 11 && run[0] == '1':
		return maskKeep(run, 3, 4), true
	default:
		return "", false
	}
}
