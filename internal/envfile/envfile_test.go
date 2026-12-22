package envfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAndPrecedence(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	content := "# comment\nENVFILE_TEST_A=hello\nENVFILE_TEST_B=\"quoted value\"\nENVFILE_TEST_C='single'\nENVFILE_TEST_EXIST=from_file\nINVALID_LINE\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENVFILE_TEST_EXIST", "from_env")
	t.Cleanup(func() {
		_ = os.Unsetenv("ENVFILE_TEST_A")
		_ = os.Unsetenv("ENVFILE_TEST_B")
		_ = os.Unsetenv("ENVFILE_TEST_C")
	})

	if err := Load(p); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("ENVFILE_TEST_A"); got != "hello" {
		t.Fatalf("A=%q", got)
	}
	if got := os.Getenv("ENVFILE_TEST_B"); got != "quoted value" {
		t.Fatalf("B=%q", got)
	}
	if got := os.Getenv("ENVFILE_TEST_C"); got != "single" {
		t.Fatalf("C=%q", got)
	}
	if got := os.Getenv("ENVFILE_TEST_EXIST"); got != "from_env" {
		t.Fatalf("existing env overwritten: %q", got)
	}
	if err := Load(filepath.Join(dir, "missing.env")); err != nil {
		t.Fatalf("missing file should be ignored: %v", err)
	}
	t.Setenv("ENVFILE_TEST_EMPTY", "")
	if got := Default("ENVFILE_TEST_EMPTY", "fallback"); got != "" {
		t.Fatalf("explicit empty env should be preserved, got %q", got)
	}
	if got := Default("ENVFILE_TEST_UNSET", "fallback"); got != "fallback" {
		t.Fatalf("unset env should use fallback, got %q", got)
	}
}
