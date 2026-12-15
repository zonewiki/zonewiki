package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, wk *Wiki, args ...string) string {
	t.Helper()
	r := wk.Store.RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

func writeRel(t *testing.T, wk *Wiki, rel, text string) {
	t.Helper()
	p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
		t.Fatal("can't write", rel)
	}
}
