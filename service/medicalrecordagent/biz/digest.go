package biz

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

func digestStrings(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func strconvInt(value int64) string {
	return strconv.FormatInt(value, 10)
}
