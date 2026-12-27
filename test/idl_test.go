package test

import (
	"os"
	"strings"
	"testing"
)

func TestFrozenIDL(t *testing.T) {
	doc, err := os.ReadFile("../docs/cross-service-interface-spec.md")
	if err != nil {
		t.Fatal(err)
	}
	normalizeNewlines := func(value []byte) string {
		return strings.ReplaceAll(strings.ReplaceAll(string(value), "\r\n", "\n"), "\r", "\n")
	}
	for _, name := range []string{"base", "consult", "pharmacy", "billing", "record", "medicalrecordassistant", "medicalrecordagent"} {
		file := "idl/" + name + ".thrift"
		src, err := os.ReadFile("../" + file)
		if err != nil {
			t.Fatal(err)
		}
		_, section, found := strings.Cut(normalizeNewlines(doc), "`"+file+"`")
		_, block, start := strings.Cut(section, "```thrift\n")
		expected, _, end := strings.Cut(block, "```")
		if !found || !start || !end || expected != normalizeNewlines(src) {
			t.Errorf("%s differs from the frozen contract", file)
		}
	}
}
