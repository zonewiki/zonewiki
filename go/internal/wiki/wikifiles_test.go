package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeWikiFiles writes each path's text (path, text, path, text …) into
// the wiki, and commits them when message is given.
func writeWikiFiles(t *testing.T, wk *Wiki, message string, files ...string) {
	t.Helper()
	var paths []string
	for i := 0; i+1 < len(files); i += 2 {
		p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(files[i]))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(files[i+1]), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if message != "" {
		if err := wk.Store.GitCommit("", message, paths...); err != nil {
			t.Fatal(err)
		}
	}
}

// gitOut: what git says to args in the wiki, trimmed; nothing where it fails.
func gitOut(wk *Wiki, args ...string) string {
	return strings.TrimSpace(wk.Store.RunGit(args...).Stdout)
}
