package mcp

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki/wikitest"
)

// A page write whose commit git fails is a tool error; the text it wrote
// stays its writer's: the next write, by another user, commits it in its
// writer's name first, not as Zonewiki's or the other's.
func TestAWriteGitFailsStaysItsWriters(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commit failing, and git's log")
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WithUsers(t, wk, "alice", "bob")
	wikitest.WritePage(t, wk, "p.md")
	wikitest.LandFiles(wk, "", "Add p", filepath.Join(wk.Store.Cfg.Data, "p.md"))
	write := func(user, text string) error {
		content, _ := json.Marshal(text)
		_, err := writeHeld(toolsFor(wk), (*Tools).writePage, jsonobj.Obj{"slug": json.RawMessage(`"p"`), "content": content, "overwrite": json.RawMessage(`true`)}, "", access.AsUser(user))
		return err
	}
	realPath := os.Getenv("PATH")
	wikitest.FailingGit(t, "commit")
	if err := write("alice", "# P\n\nalice's line\n"); err == nil {
		t.Fatal("a write git fails to commit passes")
	}
	t.Setenv("PATH", realPath)
	if err := write("bob", "# P\n\nbob's line\n"); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "-C", wk.Store.Cfg.Data, "log", "--format=%an:%s", "--", "p.md").Output()
	if got := strings.ReplaceAll(strings.TrimSpace(string(out)), "\n", "|"); err != nil || !strings.HasSuffix(got, "|alice:Save p|Zonewiki:Add p") {
		t.Errorf("p's log: %s %v", got, err)
	}
}
