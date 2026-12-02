package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// importOpWiki: a wiki with git and users: alice in the group dev, bob, and
// vera a viewer; its home page committed.
func importOpWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + wiki.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWiki(t, user("alice", "groups = dev\n")+user("bob", "")+user("vera", "role = viewer\n"))
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "index.md"), []byte("# Home\n\nWelcome.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	return wk
}

func headSHA(t *testing.T, wk *wiki.Wiki) string {
	t.Helper()
	return strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
}
