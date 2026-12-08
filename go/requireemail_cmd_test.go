package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// In a deployment without mail, `zonewiki config set require-email yes`
// writes it and `zonewiki config check` shows it: whether the wiki has
// mail only the running Zonewiki knows (a host's one-off command runs
// without the mail environment), so the commands don't ask.
func TestRequireEmailConfigCommands(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"ZONE_DATA": dir}
	getenv := func(k string) string { return env[k] }
	config := func(args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		code := configMain(wiki.NewWiki(), args, getenv, strings.NewReader(""), &out, &errs)
		return code, out.String(), errs.String()
	}
	if code, _, errs := config("set", "require-email", "yes"); code != 0 {
		t.Errorf("config set require-email yes without mail: %d %q", code, errs)
	}
	path := filepath.Join(dir, ".zone", "config")
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "require-email = yes") {
		t.Fatalf("not written: %s", b)
	}
	if code, out, errs := config("check"); code != 0 || !regexp.MustCompile(`require-email +yes`).MatchString(out) {
		t.Errorf("config check without mail: %d %q %q", code, out, errs)
	}
	if code, _, errs := config("set", "base-url", "https://wiki.example.org"); code != 0 {
		t.Errorf("config set beside require-email without mail: %q", errs)
	}
}
