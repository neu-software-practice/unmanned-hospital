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
	for _, name := range []string{"base", "consult", "pharmacy", "billing", "record", "caseassistant"} {
		file := "idl/" + name + ".thrift"
		src, err := os.ReadFile("../" + file)
		if err != nil {
			t.Fatal(err)
		}
		_, section, found := strings.Cut(string(doc), "`"+file+"`")
		_, block, start := strings.Cut(section, "```thrift\n")
		expected, _, end := strings.Cut(block, "```")
		if !found || !start || !end || expected != string(src) {
			t.Errorf("%s differs from the frozen contract", file)
		}
	}
}
