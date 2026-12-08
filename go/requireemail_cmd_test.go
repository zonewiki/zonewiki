package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
)

// In a deployment without mail, `zonewiki config set require-email yes`
// is refused (the file stays as it was), and `zonewiki config check`
// refuses a file that has it, as the start does; with mail both take it.
func TestRequireEmailConfigCommands(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"ZONE_DATA": dir}
	getenv := func(k string) string { return env[k] }
	config := func(args ...string) (int, string) {
		var out, errs bytes.Buffer
		return configMain(wiki.NewWiki(), args, getenv, strings.NewReader(""), &out, &errs), errs.String()
	}
	if code, errs := config("set", "require-email", "yes"); code == 0 || !strings.Contains(errs, "which needs mail") {
		t.Errorf("config set require-email yes without mail: %d %q", code, errs)
	}
	path := filepath.Join(dir, ".zone", "config")
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "require-email") {
		t.Fatalf("written: %s", b)
	}
	if err := settingsfile.Write(path, "require-email = yes\n"); err != nil {
		t.Fatal(err)
	}
	if code, errs := config("check"); code == 0 || !strings.Contains(errs, "which needs mail") {
		t.Errorf("config check without mail: %d %q", code, errs)
	}
	env["ZONE_MAIL_SPOOL"] = "1"
	if code, errs := config("check"); code != 0 {
		t.Errorf("config check with mail: %q", errs)
	}
	if code, errs := config("set", "require-email", "no"); code != 0 {
		t.Errorf("config set with mail: %q", errs)
	}
}
