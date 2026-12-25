package pages

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/modetest"
	"zonewiki/internal/shared/sharedtest"
)

// waitingDraftsHave checks what WaitingDrafts tells: the drafts want, and
// the lines unread of what can't be looked into.
func waitingDraftsHave(t *testing.T, pg *Pages, want []WaitingDraft, unread ...string) {
	t.Helper()
	got, untold := pg.WaitingDrafts()
	if !slices.Equal(got, want) {
		t.Errorf("the drafts %+v, want %+v", got, want)
	}
	if !slices.Equal(untold, unread) {
		t.Errorf("not told: %q, want %q", untold, unread)
	}
}

// Every draft a user left is told by its file, its user and its page; not
// one that expired, which nobody is offered any more, nor a save's note.
func TestWaitingDraftsTellsEveryUsersOwn(t *testing.T) {
	t.Parallel()
	pg := testPages(t, nil)
	waitingDraftsHave(t, pg, nil) // no folder yet
	ph := sharedtest.HoldPages(t, pg)
	for _, d := range [][2]string{{"alice", "main/deep/p"}, {"", "main/q"}, {"bob", "~/bob/home/r"}} {
		if err := pg.LeaveDraft(ph, d[0], d[1], "my words", ""); err != nil {
			t.Fatal(err)
		}
	}
	old := `{"content":"old words","base":"","at":"` + time.Now().AddDate(0, 0, -leftDraftDays-1).Format(time.RFC3339) + `"}`
	for name, text := range map[string]string{"alice/main/old.json": old, "alice/main/deep/p.taken": "{}"} {
		if err := os.WriteFile(filepath.Join(pg.LeftDraftsDir(), filepath.FromSlash(name)), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	waitingDraftsHave(t, pg, []WaitingDraft{
		{File: ".zone/drafts/_/main/q.json", Page: "main/q"},
		{File: ".zone/drafts/alice/main/deep/p.json", User: "alice", Page: "main/deep/p"},
		{File: ".zone/drafts/bob/~/bob/home/r.json", User: "bob", Page: "~/bob/home/r"},
	})
}

// A draft that doesn't parse or can't be read is told with why, however
// old, and a folder that can't be looked into, or is a link: never as if
// no draft were there.
func TestWaitingDraftsTellsWhatItCantRead(t *testing.T) {
	t.Parallel()
	pg := testPages(t, nil)
	dir := pg.LeftDraftsDir()
	for _, name := range []string{"alice/main/broken.json", "alice/main/shut.json", "bob/main/p.json"} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{"content":"cut o`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// It parses, but doesn't say when it was left: no draft Zonewiki wrote.
	if err := os.WriteFile(filepath.Join(dir, "alice", "main", "dateless.json"), []byte(`{"content":"my words"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	long := time.Now().AddDate(0, 0, -leftDraftDays-1)
	if err := os.Chtimes(filepath.Join(dir, "alice", "main", "broken.json"), long, long); err != nil {
		t.Fatal(err)
	}
	for name, to := range map[string]string{"carol": t.TempDir(), "alice/main/gone.json": "nowhere"} {
		if err := os.Symlink(to, filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Skip("no links here: ", err)
		}
	}
	modetest.Unreadable(t, filepath.Join(dir, "alice", "main", "shut.json"))
	modetest.Unreadable(t, filepath.Join(dir, "bob"))
	waitingDraftsHave(t, pg, []WaitingDraft{
		{File: ".zone/drafts/alice/main/broken.json", User: "alice", Page: "main/broken", Unread: "it is damaged"},
		{File: ".zone/drafts/alice/main/dateless.json", User: "alice", Page: "main/dateless", Unread: "it is damaged"},
		{File: ".zone/drafts/alice/main/gone.json", User: "alice", Page: "main/gone", Unread: "no such file or directory"},
		{File: ".zone/drafts/alice/main/shut.json", User: "alice", Page: "main/shut", Unread: "permission denied"},
	}, ".zone/drafts/bob: permission denied", ".zone/drafts/carol: it is a link")
}
