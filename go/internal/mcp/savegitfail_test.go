package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// A page write whose commit git fails is a tool error; the text it wrote
// stays its writer's: the next write, by another user, commits it in its
// writer's name first, not as Zonewiki's or the other's.
func TestAWriteGitFailsStaysItsWriters(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commit failing, and git's log")
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	storetest.GitOn(t, wk.Store)
	wikitest.WritePage(t, wk, "main/p.md")
	storetest.Commit(t, wk.Store, "", "Add p", filepath.Join(wk.Store.Cfg.Data, "main", "p.md"))
	write := func(user, text string) error {
		content, _ := json.Marshal(text)
		_, err := writeHeld(toolsFor(wk), (*Tools).writePage, jsonobj.Obj{"slug": json.RawMessage(`"main/p"`), "content": content, "overwrite": json.RawMessage(`true`)}, "", access.AsUser(user))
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
	r := storetest.GitIn(t, wk.Store, "main", "log", "--format=%an:%s", "--", "p.md")
	if got := strings.ReplaceAll(strings.TrimSpace(r.Stdout), "\n", "|"); r.Code != 0 || !strings.HasSuffix(got, "|alice:Save main/p|Zonewiki:Add p") {
		t.Errorf("p's log: %s %d %s", got, r.Code, r.Stderr)
	}
}
