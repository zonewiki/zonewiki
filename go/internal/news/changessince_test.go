package news

// How many changes a watcher is told of since they looked, and by whom
// (changesSince): from the move on, for a moved page, and nothing a git
// that fails can't give. On news's own helpers (testNews), so the file
// moves with news (go/internal/news) as it is.

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// newsHistory: test news with git and users: alice in dev and ops, carol
// in dev, bob in ops; the main space everyone's (the wiki's historyWiki).
func newsHistory(t *testing.T) *newsWiki {
	t.Helper()
	wk := testNews(t, nil)
	newsWithGroups(t, wk, nil, "alice:dev,ops", "carol:dev", "bob:ops")
	return wk
}

// newsWithGroups: users as "name" or "name:group,group", and the groups
// made of groups (group → what it includes), as a settings file would give
// them; each group's folder its people's, as a space's file of
// @<group>:writes makes it (the wiki's withGroups).
func newsWithGroups(t *testing.T, wk *newsWiki, includes map[string][]string, users ...string) {
	t.Helper()
	s := wk.Store.Settings()
	s.Users, s.Includes = map[string]*people.User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &people.User{Name: name, Role: people.RoleEditor}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
	accesstest.WriteGroupSpaces(t, wk.Access, s)
	storetest.StartStores(t, wk.Store, wk.Store.Settings()) // a user's own space, which no space's file makes
}

// newsWithUsers: these users and no groups (the wiki's withUsers).
func newsWithUsers(t *testing.T, wk *newsWiki, names ...string) {
	t.Helper()
	s := wk.Store.Settings()
	s.Users = map[string]*people.User{}
	for _, n := range names {
		s.Users[n] = &people.User{Name: n, Role: people.RoleEditor}
	}
	storetest.StartStores(t, wk.Store, s)
}

// newsCommitText lands text at the page rel as user with msg, through the
// store (whichever keeps the wiki); the version's id.
func newsCommitText(t *testing.T, wk *newsWiki, user, rel, text, msg string) string {
	t.Helper()
	wk.Access.PageStore() // opened, as a door's read opens it before a write
	sha, err := wk.Store.Land(store.Landing{User: user, Message: commitwords.Subject(msg), Writes: []storage.Write{{Rel: rel, Text: &text}}})
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

// newsMovePageTo renames slug to newSlug as user, asked and answered (the
// wiki's movePageTo, through content's RenamePageOp as the wiki's door).
func newsMovePageTo(t *testing.T, wk *newsWiki, user access.Asker, slug, newSlug string) {
	t.Helper()
	_, _, err := wk.CheckRename(user, slug, newSlug, "")
	yes := ""
	var ask *shared.AskError
	if errors.As(err, &ask) {
		yes = ask.Digest()
	}
	wk.Content.WithPagesLocked(func(ph shared.PagesHeld) { _, _, err = wk.RenamePageOp(ph, user, slug, newSlug, "", yes) })
	if err != nil {
		t.Fatal(err)
	}
}

// newsFailingGit: from here to the test's end git exits 1, saying nothing
// on its standard output, when one of its arguments is sub, and is itself
// otherwise ("": it always fails). It changes PATH: no t.Parallel()
// (as plaintest.FailingGit).
func newsFailingGit(t *testing.T, sub string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do [ -z '" + sub + "' ] || [ \"$a\" = '" + sub + "' ] && { echo 'fatal: failing on purpose' >&2; exit 1; }; done\n" +
		"[ -z '" + sub + "' ] && exit 1\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// newsStderrOf: what f writes on standard error, Zonewiki's log among it.
// It swaps os.Stderr, the process's: never from a test that runs in
// parallel (as plaintest.StderrOf).
func newsStderrOf(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}

// Updates count only what happened since the move on a moved watched page:
// alice saw p in dev, carol changed it there, alice moved it to ops, bob
// changed it there: one change, bob's, and no version from before the move
// to diff from.
func TestAWatchedPagesNewsStartAtTheMove(t *testing.T) {
	t.Parallel()
	wk := newsHistory(t)
	alice := access.AsUser("alice")
	seen := newsCommitText(t, wk, "alice", layouttest.Space("dev", "p.md"), "# P\n\none\n", "Create dev/p")
	wk.SetWatch(alice, layouttest.Space("dev", "p"), true)
	wk.ChangeWatches("alice", func(w *shared.Watched) bool {
		if w.Seen == nil {
			w.Seen = map[string]shared.SeenAt{}
		}
		w.Seen[layouttest.Space("dev", "p")] = shared.SeenAt{At: 1, Sha: seen}
		return true
	})
	newsCommitText(t, wk, "carol", layouttest.Space("dev", "p.md"), "# P\n\ntwo\n", "Update dev/p")
	newsCommitText(t, wk, "carol", layouttest.Space("dev", "p.md"), "# P\n\nthree\n", "Update dev/p")
	newsMovePageTo(t, wk, alice, layouttest.Space("dev", "p"), layouttest.Space("ops", "p"))
	newsCommitText(t, wk, "bob", layouttest.Space("ops", "p.md"), "# P\n\nfour\n", "Update ops/p")
	n, by, base := changesSince(wk.WatchesOf("alice"), wk.News, alice, layouttest.Space("ops", "p"))
	if n != 1 || by != "bob" || base != "" {
		t.Errorf("news of the moved page: %d by %q since %q", n, by, base)
	}
}

// What tells a watcher the changes since they looked, and finds git
// failing, says so in Zonewiki's log and tells nothing it doesn't know: no
// changes (the row keeps the last change). Content's half, no other
// author, is content's test of the same name.
func TestAHistoryGitCantGiveIsLogged(t *testing.T) {
	newsOnDiskOnly(t, "a git history broken by hand (RunGit), which only a git repository has")
	wk := testNews(t, nil)
	newsWithUsers(t, wk, "alice", "bob")
	newsCommitText(t, wk, "bob", "main/p.md", "# P\n", "Add p")
	newsFailingGit(t, "log")
	var n int
	var by, base string
	said := newsStderrOf(t, func() {
		n, by, base = changesSince(shared.Watched{}, wk.News, access.AsUser("alice"), "main/p")
	})
	if n != 0 || by != "" || base != "" {
		t.Errorf("told: %d %q %q", n, by, base)
	}
	if strings.Count(said, "failing on purpose") != 1 || strings.Contains(said, "bob") {
		t.Errorf("logged: %q", said)
	}
}

// A watch begun in the hour that comes twice as summer time ends: a page's
// changes are told from its start on, by when each was made, not by the
// clock's reading, which was the same an hour before (02:20, 02:30 and
// 02:50 in Vienna, the last of them the first one made).
func TestNewsInTheHourThatComesTwiceStartAtTheWatch(t *testing.T) {
	newsOnDiskOnly(t, "commits dated by hand, which only a git repository has")
	t.Parallel()
	wk := testNews(t, nil)
	newsWithUsers(t, wk, "alice", "bob")
	vienna, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	s := *wk.Current.Load()
	s.Zone = vienna
	wk.Current.Store(&s)
	page := filepath.Join(wk.Cfg.Data, place.MainSpaceName, "p.md")
	for _, at := range []string{"2026-10-25T00:50:00Z", "2026-10-25T01:20:00Z", "2026-10-25T01:30:00Z"} {
		if err := os.WriteFile(page, []byte("# P\n\n"+at+"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"add", "p.md"}, {"commit", "-q", "-m", at}} {
			cmd := exec.Command("git", args...) // GitIn's takes no date
			cmd.Dir = filepath.Dir(page)
			cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=bob", "GIT_AUTHOR_EMAIL=bob@zone", "GIT_COMMITTER_NAME=Zonewiki",
				"GIT_COMMITTER_EMAIL=zone@zone", "GIT_AUTHOR_DATE="+at, "GIT_COMMITTER_DATE="+at)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
	}
	w := shared.Watched{Watch: map[string]int64{"main/p": time.Date(2026, 10, 25, 1, 10, 0, 0, time.UTC).Unix()}}
	if n, by, base := changesSince(w, wk.News, access.AsUser("alice"), "main/p"); n != 2 || by != "bob" || base == "" {
		t.Errorf("news of the page: %d by %q since %q, want 2 by bob since the one before the watch", n, by, base)
	}
}

// The changes told stop at the first version the watcher couldn't see
// (design row 4): a page's history goes on across a rename in its place,
// and here it was a hidden file (notes/.draft.md, no one's page), changed
// twice by dave by hand, before it was renamed to notes/p.md and alice
// changed it. Bob, who watches it since long before, is told of the
// rename and alice's change, never of dave's.
func TestAWatchersNewsStopAtAVersionTheyCouldntSee(t *testing.T) {
	newsOnDiskOnly(t, "commits made with git by hand (RunGit), which only a git repository has")
	t.Parallel()
	wk := testNews(t, nil)
	newsWithUsers(t, wk, "alice", "bob")
	hand := func(args ...string) {
		if r := storetest.GitIn(t, wk.Store, place.MainSpaceName, args...); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	draft := filepath.Join(wk.Cfg.Data, place.MainSpaceName, "notes", ".draft.md")
	for _, text := range []string{"# P\n\none\n", "# P\n\none\ntwo\n"} {
		_ = os.MkdirAll(filepath.Dir(draft), 0o777)
		if err := os.WriteFile(draft, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		hand("add", "notes/.draft.md")
		hand("commit", "-q", "--author", "dave <dave@example.org>", "-m", "draft", "--", "notes/.draft.md")
	}
	hand("mv", "notes/.draft.md", "notes/p.md")
	hand("commit", "-q", "--author", "carol <carol@example.org>", "-m", "publish")
	newsCommitText(t, wk, "alice", "main/notes/p.md", "# P\n\none\ntwo\nthree\n", "Update main/notes/p")
	w := shared.Watched{Watch: map[string]int64{"main/notes/p": 1}}
	n, by, base := changesSince(w, wk.News, access.AsUser("bob"), "main/notes/p")
	if n != 2 || strings.Contains(by, "dave") || base != "" {
		t.Errorf("bob's news of the page: %d by %q since %q, want 2, none of dave's, since none", n, by, base)
	}
}
