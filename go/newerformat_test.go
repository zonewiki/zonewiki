package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// zonewiki user list and user add refuse a folder in a newer Zonewiki's
// format (5, in .zone/format) as the start does, in the newer format's
// words, and leave its settings as they were.
func TestUserCommandsRefuseANewerFormat(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".zone"), 0o777); err != nil {
		t.Fatal(err)
	}
	settings := "[user anna]\nrole = admin\n"
	for name, text := range map[string]string{"format": "5\n", "config": settings} {
		if err := os.WriteFile(filepath.Join(dir, ".zone", name), []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	for _, args := range [][]string{{"list"}, {"add", "bob"}} {
		var out, errs bytes.Buffer
		code := userMain(wiki.NewWiki(), args, getenv, strings.NewReader("password\npassword\n"), &out, &errs)
		if code == 0 || !strings.Contains(errs.String(), "which a newer Zonewiki wrote") {
			t.Errorf("user %v: %d %q %q", args, code, out.String(), errs.String())
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".zone", "config")); string(b) != settings {
		t.Errorf("the settings are now %q", b)
	}
}
