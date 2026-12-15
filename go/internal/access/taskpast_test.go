package access

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// accessTaskPast: an Access with git and users (alice in dev, bob) whose
// history holds every task's files in the main space's folder, as an
// earlier Zonewiki kept them: alice's private task's (t-alice), dev's
// (t-dev), the main task's (t-shared) and those of a task deleted for
// good (t-gone), each task in its owner's tasks file of the earlier
// layout, in the format before spaces (1); then moved as Zonewiki 0.8's
// move did, and the wiki's format checked. The wiki's taskPastWiki and
// taskPastMove, for the access layer's question.
func accessTaskPast(t *testing.T) *Access {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	ac, _ := configAccess(t, user("alice", "groups = dev\n")+user("bob", ""))
	ac.Cfg.Caps.History = true
	if err := ac.GitSetup(); err != nil {
		t.Fatal(err)
	}
	write := func(rel, text string) {
		p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
			t.Fatal("can't write", rel)
		}
	}
	for rel, text := range map[string]string{
		".zone-format":                          "1\n",
		"_tasks/files/t-alice/_assets/scan.png": "PNG",
		"_tasks/files/t-dev/_assets/spec.txt":   "spec",
		"_tasks/files/t-dev/_assets/old.txt":    "old",
		"_tasks/files/t-shared/_assets/s.txt":   "s",
		"_tasks/files/t-gone/_assets/g.txt":     "g",
	} {
		write(rel, text)
	}
	for rel, id := range map[string]string{"private/alice/_tasks/tasks.json": "t-alice", "groups/dev/_tasks/tasks.json": "t-dev", "_tasks/tasks.json": "t-shared"} {
		p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := taskfiles.Write(p, []*Task{{ID: id, Title: "Task " + id, CreatedAt: "2026-01-02T10:00:00"}}, false); err != nil {
			t.Fatal(err)
		}
	}
	accessTaskPastGit(t, ac, "add", "-A")
	accessTaskPastGit(t, ac, "commit", "-q", "-m", "Tasks and their files in the earlier layout")
	for from, to := range map[string]string{
		"private/alice/_tasks/tasks.json": "spaces/~/alice/_tasks/tasks.json",
		"groups/dev/_tasks/tasks.json":    "spaces/dev/_tasks/tasks.json",
		"_tasks/files/t-alice":            "spaces/~/alice/_tasks/files/t-alice",
		"_tasks/files/t-dev":              "spaces/dev/_tasks/files/t-dev",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(ac.Cfg.Data, filepath.FromSlash(to))), 0o777); err != nil {
			t.Fatal(err)
		}
		accessTaskPastGit(t, ac, "mv", from, to)
	}
	write(".zone-format", "2\n")
	accessTaskPastGit(t, ac, "add", "-A")
	accessTaskPastGit(t, ac, "commit", "-q", "-m", commitwords.FoldersMoved.Say())
	if _, err := ac.CheckWikiFormat(); err != nil {
		t.Fatal(err)
	}
	return ac
}

// accessTaskPastGit: git run on ac's folder, its output trimmed; a failure
// fails the test.
func accessTaskPastGit(t *testing.T, ac *Access, args ...string) string {
	t.Helper()
	r := ac.RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// Every version the main space's _tasks/files/ holds is the main space's,
// those from when every task's files lay there too (t-gone's, a task
// deleted for good then): bob, in the main space, reads it, a visitor
// doesn't, and dev's folder's past stays dev's.
func TestTheMainTaskFoldersWholePastIsTheMainSpaces(t *testing.T) {
	t.Parallel()
	ac := accessTaskPast(t)
	rel, devRel := "_tasks/files/t-gone/_assets/g.txt", "spaces/dev/_tasks/files/t-dev/_assets/spec.txt"
	added := accessTaskPastGit(t, ac, "log", "--diff-filter=A", "--format=%H", "--", rel)
	moved := accessTaskPastGit(t, ac, "rev-parse", "HEAD")
	if added == "" || !ac.CanSeeInHistoryAt(AsUser("bob"), rel, added) || !ac.CanSeeInHistory(AsUser("bob"), rel) {
		t.Errorf("bob doesn't read the main space's task file %s as committed at %.9s", rel, added)
	}
	if ac.CanSeeInHistoryAt(AsUser(store.Visitor), rel, added) {
		t.Error("a visitor reads a task's file in the past")
	}
	if ac.CanSeeInHistoryAt(AsUser("bob"), devRel, moved) || !ac.CanSeeInHistoryAt(AsUser("alice"), devRel, moved) {
		t.Error("dev's folder's past isn't dev's")
	}
	// Made public, a visitor (in the main space as its everyone) neither;
	// nor bob once the main space is alice's alone.
	ac.Cfg.Public = store.PublicView
	for members, who := range map[string]string{"everyone": store.Visitor, "alice": "bob"} {
		writeSpace(t, ac, place.MainSpaceFile, "members = "+members+"\n")
		if !ac.CanSeeInHistoryAt(AsUser("alice"), rel, added) || ac.CanSeeInHistoryAt(AsUser(who), rel, added) || ac.CanSeeInHistory(AsUser(who), rel) {
			t.Errorf("members = %s: alice doesn't read %s, or %s does", members, rel, who)
		}
	}
}
