package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pageHistoryWrite writes text to the file rel of main/ and, with a message,
// commits it; its commit's id ("" without a message).
func pageHistoryWrite(t *testing.T, st *Store, rel, text, message string) string {
	t.Helper()
	p := filepath.Join(gitStoreMain(st).dir(), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	if message == "" {
		return ""
	}
	if err := st.GitCommit("", message, p); err != nil {
		t.Fatal(err)
	}
	return pageHistoryHead(t, st)
}

// pageHistoryHead: the commit HEAD is at.
func pageHistoryHead(t *testing.T, st *Store) string {
	t.Helper()
	r := gitStoreMain(st).RunGit("rev-parse", "HEAD")
	if r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// pageHistoryRename renames the file from to to and commits it; the commit.
func pageHistoryRename(t *testing.T, st *Store, from, to string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(gitStoreMain(st).dir(), filepath.FromSlash(to))), 0o777); err != nil {
		t.Fatal(err)
	}
	if r := gitStoreMain(st).RunGit("mv", from, to); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := gitStoreMain(st).RunGit("commit", "-q", "-m", "Rename "+from); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return pageHistoryHead(t, st)
}
