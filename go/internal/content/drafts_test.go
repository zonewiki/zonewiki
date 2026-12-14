package content

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store"
)

// The drafts another user left are the ones committed in their name
// first: never the asker's own, only those in what the write takes, in
// order; and a copy of the drafts read is no way to change who wrote one.
func TestOthersDraftsAreOthersAndACopy(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	cn.Cfg.Caps.History = true
	cn.PageStore() // opened before the drafts are noted, as the wiki does
	for rel, user := range map[string]string{"b.md": "bob", "a.md": "bob", "own.md": "alice", "out.md": "carol"} {
		cn.NoteDraft(filepath.Join(cn.Cfg.Data, rel), user)
	}
	got, err := cn.othersDrafts(access.Asker{Name: "alice"}, func(rel string) bool { return rel != "out.md" })
	if want := []string{"a.md", "b.md"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("others' drafts: %q, %v; want %q", got, err, want)
	}
	drafts, err := cn.Writers()
	if err != nil {
		t.Fatal(err)
	}
	drafts["a.md"] = "alice"
	delete(drafts, "b.md")
	if a, b := draftWriterOf(cn, filepath.Join(cn.Cfg.Data, "a.md")), draftWriterOf(cn, filepath.Join(cn.Cfg.Data, "b.md")); a != "bob" || b != "bob" {
		t.Errorf("a change to the copy changed the drafts: a.md %q, b.md %q", a, b)
	}
}

// Who wrote a draft is the asker's to say, not the settings' list of
// users: with settings that list none (a content made without users, as
// here), another's draft is still named theirs and committed in their name
// before a write of the page, of many pages, and before the exit. Only a
// user watches: not a nameless asker, not a visitor.
func TestOthersDraftsAreTheirsWhateverTheSettingsList(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testContent(t, nil)
	if cn.Settings().Users != nil {
		t.Fatal("the settings list users")
	}
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cn.ForgetDrafts("p.md", "q.md", "r.md") })
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, rel) }
	for _, rel := range []string{"p.md", "q.md", "r.md"} {
		writeTestPage(t, cn, rel)
		cn.NoteDraft(at(rel), "bob")
	}
	last := func(rel string) string {
		return strings.TrimSpace(cn.RunGit("log", "-1", "--format=%an: %s", "--", rel).Stdout)
	}
	alice := access.AsUser("alice")
	if got := cn.OtherAuthor(at("p.md"), "alice"); got != "bob" {
		t.Errorf("the other author: %q", got)
	}
	if got, err := cn.commitAuthorOf(at("p.md"), "alice"); got != "bob" || err != nil {
		t.Errorf("a commit of p names %q, %v", got, err)
	}
	if err := cn.CommitOthersDraft(alice, "p", at("p.md")); err != nil || last("p.md") != "bob: Save p" {
		t.Errorf("bob's draft of p before alice's write: %v, %q", err, last("p.md"))
	}
	if err := cn.CommitOthersDrafts(alice, func(rel string) bool { return rel == "q.md" }); err != nil || last("q.md") != "bob: Save q" {
		t.Errorf("bob's draft of q before alice's write: %v, %q", err, last("q.md"))
	}
	cn.CommitDrafts()
	if got := last("r.md"); got != "bob: Save r" {
		t.Errorf("bob's draft of r before the exit: %q", got)
	}
	for _, c := range []struct {
		user access.Asker
		want bool
	}{{alice, true}, {access.Asker{}, false}, {access.AsUser(store.Visitor), false}} {
		if cn.MayWatch(c.user) != c.want {
			t.Errorf("%q may watch: %v", c.user.Name, !c.want)
		}
	}
}
