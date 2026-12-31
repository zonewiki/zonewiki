package gitstore

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// historyGitRun: git run in dir as the test's author at, failing the test
// on an error; its output trimmed.
func historyGitRun(t *testing.T, dir, user string, at time.Time, args ...string) string {
	t.Helper()
	return historyGitRunAuthored(t, dir, user, at, at, args...)
}

// historyGitRunAuthored: historyGitRun, its author's date authorAt (in
// its own offset).
func historyGitRunAuthored(t *testing.T, dir, user string, at, authorAt time.Time, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	date := strconv.FormatInt(at.Unix(), 10) + " +0000"
	authored := strconv.FormatInt(authorAt.Unix(), 10) + " " + authorAt.Format("-0700")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME="+user, "GIT_AUTHOR_EMAIL="+user+"@zone", "GIT_COMMITTER_NAME="+user,
		"GIT_COMMITTER_EMAIL="+user+"@zone", "GIT_AUTHOR_DATE="+authored, "GIT_COMMITTER_DATE="+date,
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// historyGitWrite: text written at rel in dir, its folders made.
func historyGitWrite(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// historyGitMake: storagetest's HistoryKit.Make for the git store: each
// step a commit (git add -A), its loose objects kept (LoseVersion,
// LoseText remove one).
func historyGitMake(t *testing.T, rules storage.NameRules, steps []storagetest.HistoryStep, unversioned map[string]string) (storage.History, []storage.Version) {
	dir := t.TempDir()
	historyGitRun(t, dir, "x", time.Now(), "init", "-q", "-b", "main")
	historyGitRun(t, dir, "x", time.Now(), "config", "gc.auto", "0")
	var vs []storage.Version
	for _, s := range steps {
		for to, from := range s.Move { // before Put, which may give the to rel a new text
			if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(filepath.FromSlash(to))), 0o755); err != nil {
				t.Fatal(err)
			}
			historyGitRun(t, dir, s.User, s.At, "mv", "--", from, to)
		}
		for _, rel := range slices.Sorted(maps.Keys(s.Put)) {
			historyGitWrite(t, dir, rel, s.Put[rel])
		}
		for _, rel := range s.Remove {
			historyGitRun(t, dir, s.User, s.At, "rm", "-q", "-f", "--", rel)
		}
		historyGitRun(t, dir, s.User, s.At, "add", "-A")
		authorAt := s.AuthorAt
		if authorAt.IsZero() {
			authorAt = s.At
		}
		historyGitRunAuthored(t, dir, s.User, s.At, authorAt, "commit", "-q", "--allow-empty", "-m", s.Message)
		vs = append(vs, storage.Version(historyGitRun(t, dir, s.User, s.At, "rev-parse", "HEAD")))
	}
	for rel, text := range unversioned {
		historyGitWrite(t, dir, rel, text)
	}
	st, err := Open(dir, rules, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return st, vs
}

// historyGitLose: the loose object id removed from the repository of h.
func historyGitLose(t *testing.T, h storage.History, id string) {
	t.Helper()
	p := filepath.Join(h.(*Store).root, ".git", "objects", id[:2], id[2:])
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
}

// historyGitKit: the git store's HistoryKit.
var historyGitKit = storagetest.HistoryKit{
	Make: historyGitMake,
	Break: func(t *testing.T, h storage.History) {
		if err := os.WriteFile(filepath.Join(h.(*Store).root, ".git", "HEAD"), []byte("garbage\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	},
	LoseVersion: func(t *testing.T, h storage.History, v storage.Version) { historyGitLose(t, h, string(v)) },
	LoseText: func(t *testing.T, h storage.History, v storage.Version, rel string) {
		dir := h.(*Store).root
		historyGitLose(t, h, historyGitRun(t, dir, "x", time.Now(), "rev-parse", string(v)+":"+rel))
	},
	Merged: func(t *testing.T, rules storage.NameRules) (storage.History, []storage.Version) {
		at := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
		h, vs := historyGitMake(t, rules, []storagetest.HistoryStep{
			{User: "alice", Message: "base", At: at, Put: map[string]string{"main/a.md": "a\n", "main/b.md": "b\n"}},
		}, nil)
		dir := h.(*Store).root
		git := func(args ...string) string { return historyGitRun(t, dir, "alice", at.Add(time.Hour), args...) }
		git("checkout", "-q", "-b", "side")
		historyGitWrite(t, dir, "main/side.md", "side\n")
		git("add", "-A")
		git("commit", "-q", "-m", "side")
		side := git("rev-parse", "HEAD")
		git("checkout", "-q", "main")
		git("mv", "main/a.md", "main/moved.md")
		historyGitWrite(t, dir, "main/b.md", "b changed\n")
		git("add", "-A")
		git("commit", "-q", "-m", "main")
		main := git("rev-parse", "HEAD")
		git("merge", "-q", "--no-ff", "-m", "merged", "side")
		return h, append(vs, storage.Version(main), storage.Version(side), storage.Version(git("rev-parse", "HEAD")))
	},
}

// The git store holds the history's contract, the merge and the lost
// object cases too.
func TestGitstoreHoldsTheHistorysContract(t *testing.T) {
	t.Parallel()
	storagetest.RunHistory(t, historyGitKit)
}

// A wiki whose .git went away under it answers its history with an
// error, never with what a repository around it holds, nor "no history".
func TestGitstoreHistoryWithoutItsRepositoryIsAnError(t *testing.T) {
	t.Parallel()
	outer := t.TempDir()
	historyGitRun(t, outer, "x", time.Now(), "init", "-q", "-b", "main")
	historyGitWrite(t, outer, "wiki/main/a.md", "a\n")
	historyGitRun(t, outer, "x", time.Now(), "add", "-A")
	historyGitRun(t, outer, "x", time.Now(), "commit", "-q", "-m", "outer")
	st, err := Open(filepath.Join(outer, "wiki"), storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	n := 0
	if err := st.Log(ctx, storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { n++; return true }); err == nil || n > 0 {
		t.Errorf("Log without .git: %v after %d versions, want an error and none", err, n)
	}
	if head, err := st.Head(ctx); err == nil {
		t.Errorf("Head without .git: %q, want an error", head)
	}
	if got, err := st.Unversioned(ctx, storage.UnversionedAsk{In: storage.Whole()}); err == nil {
		t.Errorf("Unversioned without .git: %v, want an error", got)
	}
	for _, ask := range []storage.DeletedAsk{{In: storage.Whole()}, {Rel: "main/a.md"}} {
		if err := st.Deleted(ctx, ask, func(storage.Removal) bool { return true }); err == nil {
			t.Errorf("Deleted(%+v) without .git: no error", ask)
		}
	}
	head := storage.Version(historyGitRun(t, outer, "x", time.Now(), "rev-parse", "HEAD"))
	if text, err := st.TextAt(ctx, head, "main/a.md"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("TextAt without .git: %q %v, want a failure", text, err)
	}
	if err := st.Changes(ctx, []storage.Version{head}, storage.ChangesAsk{}, func(storage.Change) bool { return true }); err == nil {
		t.Error("Changes without .git: no error")
	}
}

// A user's versions are found by their own name whatever the
// repository's .mailmap says (check F8): a mailmap can't hide that a
// name wrote something.
func TestGitstoreLogsAnAuthorPastTheMailmap(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	h, vs := historyGitMake(t, storagetest.Rules(), []storagetest.HistoryStep{
		{User: "bob", Message: "bob's", At: at, Put: map[string]string{"main/a.md": "a\n"}},
		{User: "alice", Message: "the mailmap", At: at.Add(time.Hour), Put: map[string]string{".mailmap": "alice <alice@zone> <bob@zone>\n"}},
	}, nil)
	var got []storage.Version
	err := h.Log(t.Context(), storage.LogAsk{In: storage.Whole(), Author: "bob"}, func(c storage.Change) bool { got = append(got, c.ID); return true })
	if err != nil || !slices.Equal(got, vs[:1]) {
		t.Errorf("Log of bob's versions: %q %v, want %q", got, err, vs[:1])
	}
}

// A repository without a commit has no history: Head "" with no error,
// every walk empty, a file's diff all of it added.
func TestGitstoreHistoryWithoutACommitIsEmpty(t *testing.T) {
	t.Parallel()
	h, _ := historyGitMake(t, storagetest.Rules(), nil, map[string]string{"main/a.md": "# A\n"})
	ctx := t.Context()
	if head, err := h.Head(ctx); head != "" || err != nil {
		t.Errorf("Head: %q %v, want none", head, err)
	}
	see := func(storage.Change) bool { t.Error("Log saw a version"); return true }
	if err := h.Log(ctx, storage.LogAsk{In: storage.Whole()}, see); err != nil {
		t.Errorf("Log: %v", err)
	}
	if err := h.Deleted(ctx, storage.DeletedAsk{In: storage.Whole()}, func(storage.Removal) bool { return true }); err != nil {
		t.Errorf("Deleted: %v", err)
	}
	if d, err := h.Diff(ctx, storage.DiffAsk{FromRel: "main/a.md"}); err != nil || !strings.Contains(d, "+# A") {
		t.Errorf("Diff of a file never versioned: %q %v", d, err)
	}
}

// What git's index holds apart from the newest commit is told apart: a
// file added to it (Added), one removed (Removed), one untracked.
func TestGitstoreUnversionedTellsTheIndexApart(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	h, _ := historyGitMake(t, storagetest.Rules(), []storagetest.HistoryStep{
		{User: "alice", Message: "first", At: at, Put: map[string]string{"main/a.md": "a\n", "main/b.md": "b\n"}},
	}, map[string]string{"main/added.md": "new\n", "main/loose.md": "x\n"})
	dir := h.(*Store).root
	historyGitRun(t, dir, "alice", at, "add", "main/added.md")
	historyGitRun(t, dir, "alice", at, "rm", "-q", "main/b.md")
	if err := os.WriteFile(filepath.Join(dir, "main/a.md"), []byte("a changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := h.Unversioned(t.Context(), storage.UnversionedAsk{In: storage.Whole()})
	var show []string
	for _, u := range got {
		show = append(show, string(u.How)+" "+u.Rel)
	}
	slices.Sort(show)
	if want := []string{"? main/loose.md", "A main/added.md", "D main/b.md", "M main/a.md"}; err != nil || !slices.Equal(show, want) {
		t.Errorf("Unversioned: %q %v, want %q", show, err, want)
	}
	if d, err := h.Diff(t.Context(), storage.DiffAsk{FromRel: "main/a.md"}); err != nil || !strings.Contains(d, "+a changed") {
		t.Errorf("Diff of a changed file: %q %v", d, err)
	}
}

// A wiki whose .git is damaged (a HEAD git can't read) inside another
// repository answers with an error, never with the outer repository's
// history or files; so too where the wiki's parent has a ':' in its name,
// which splits a GIT_CEILING_DIRECTORIES list in two.
func TestGitstoreHistoryOfADamagedRepositoryIsAnError(t *testing.T) {
	t.Parallel()
	for name, parent := range map[string]string{"plain": "outer", "a colon": "a:b"} {
		t.Run(name, func(t *testing.T) {
			outer := filepath.Join(t.TempDir(), parent)
			if err := os.Mkdir(outer, 0o755); err != nil {
				t.Fatal(err)
			}
			wiki, sha := historyDamagedOuter(t, outer)
			historyDamagedCheck(t, wiki, sha)
		})
	}
}

// The same where the wiki's root is relative ("wiki" from the outer
// folder, "." from the wiki's): git ignores a relative
// GIT_CEILING_DIRECTORIES, so only the wiki's repository named outright
// keeps git from walking up to the outer one.
func TestGitstoreHistoryOfADamagedRepositoryByARelativeRoot(t *testing.T) {
	outer := t.TempDir()
	wiki, sha := historyDamagedOuter(t, outer)
	t.Run("wiki", func(t *testing.T) {
		t.Chdir(outer)
		historyDamagedCheck(t, "wiki", sha)
	})
	t.Run("dot", func(t *testing.T) {
		t.Chdir(wiki)
		historyDamagedCheck(t, ".", sha)
	})
}

// historyDamagedOuter: a repository in outer with o.md committed, and a
// wiki repository in outer/wiki with a.md committed; the wiki's folder
// and the outer commit's id.
func historyDamagedOuter(t *testing.T, outer string) (string, string) {
	t.Helper()
	historyGitRun(t, outer, "x", time.Now(), "init", "-q", "-b", "main")
	historyGitWrite(t, outer, "o.md", "outer secret\n")
	historyGitRun(t, outer, "x", time.Now(), "add", "-A")
	historyGitRun(t, outer, "x", time.Now(), "commit", "-q", "-m", "outer")
	sha := historyGitRun(t, outer, "x", time.Now(), "rev-parse", "HEAD")
	wiki := filepath.Join(outer, "wiki")
	historyGitRun(t, outer, "x", time.Now(), "init", "-q", "-b", "main", wiki)
	historyGitWrite(t, wiki, "main/a.md", "a\n")
	historyGitRun(t, wiki, "x", time.Now(), "add", "-A")
	historyGitRun(t, wiki, "x", time.Now(), "commit", "-q", "-m", "wiki")
	return wiki, sha
}

// historyDamagedCheck: the store opened at dir, its .git broken, answers
// every history ask with an error and nothing of the outer commit sha.
func historyDamagedCheck(t *testing.T, dir, sha string) {
	t.Helper()
	st, err := Open(dir, storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	historyGitKit.Break(t, st)
	ctx := t.Context()
	n := 0
	if err := st.Log(ctx, storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { n++; return true }); err == nil || n > 0 {
		t.Errorf("Log of a damaged .git: %v after %d versions, want an error and none", err, n)
	}
	if text, err := st.TextAt(ctx, storage.Version(sha), "o.md"); err == nil {
		t.Errorf("TextAt of the outer repository's commit: %q, want an error", text)
	}
	if v, err := st.Head(ctx); err == nil {
		t.Errorf("Head of a damaged .git: %q, want an error", v)
	}
	if got, err := st.Unversioned(ctx, storage.UnversionedAsk{In: storage.Whole()}); err == nil {
		t.Errorf("Unversioned of a damaged .git: %v, want an error", got)
	}
}

// A version is a commit: the id of a tree or a blob is no version, so a
// file of a subtree can't be read under another name (TextAt(tree of
// spaces/priv, "p.md")).
func TestGitstoreTextAtTakesOnlyACommit(t *testing.T) {
	t.Parallel()
	h, vs := historyGitMake(t, storagetest.Rules(), []storagetest.HistoryStep{
		{User: "alice", Message: "first", At: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC), Put: map[string]string{layouttest.Space("priv", "p.md"): "secret\n"}},
	}, nil)
	dir := h.(*Store).root
	tree := historyGitRun(t, dir, "x", time.Now(), "rev-parse", string(vs[0])+":priv")
	blob := historyGitRun(t, dir, "x", time.Now(), "rev-parse", string(vs[0])+":priv/p.md")
	for _, c := range [][2]string{{tree, "p.md"}, {blob, "p.md"}} {
		if text, err := h.TextAt(t.Context(), storage.Version(c[0]), c[1]); !errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("TextAt(%s, %s): %q %v, want ErrNoVersion", c[0], c[1], text, err)
		}
		if _, err := h.OpenAt(t.Context(), storage.Version(c[0]), c[1]); !errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("OpenAt(%s, %s): %v, want ErrNoVersion", c[0], c[1], err)
		}
	}
}

// The git store names an unversioned file's writer from its drafts: each
// draft's own, a hand edit nobody's, forgotten once a version takes it.
func TestGitstoreHoldsTheHistoryWritersContract(t *testing.T) {
	t.Parallel()
	storagetest.RunHistoryWriters(t, "git", func(t *testing.T, rules storage.NameRules, hooks storage.Hooks, files map[string]string) storage.Pages {
		st, _ := gitLandStore(t, rules, hooks, files)
		return st
	}, func(t *testing.T, st storage.Pages, rel, text string) {
		historyGitWrite(t, st.(*Store).root, rel, text)
	})
}

// A file .gitignore hides is told as Ignored where that is asked, of one
// file and of a part, and named nowhere else; a file git tracks in an
// ignored folder is one like any other.
func TestGitstoreUnversionedTellsWhatGitIgnores(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	h, _ := historyGitMake(t, storagetest.Rules(), []storagetest.HistoryStep{
		{User: "alice", Message: "first", At: at, Put: map[string]string{"main/drafts/kept.md": "a\n", "main/drafts/same.md": "b\n"}},
	}, map[string]string{"main/drafts/hidden.md": "x\n", "main/drafts/kept.md": "a changed\n", "main/loose.md": "y\n", "main/.gitignore": "drafts/\n"})
	for _, c := range []struct {
		ask  storage.UnversionedAsk
		want []string
	}{
		{storage.UnversionedAsk{Rel: "main/drafts/hidden.md", Ignored: true}, []string{"! main/drafts/hidden.md"}},
		{storage.UnversionedAsk{Rel: "main/drafts/hidden.md"}, nil},
		{storage.UnversionedAsk{Rel: "main/drafts/kept.md", Ignored: true}, []string{"M main/drafts/kept.md"}},
		{storage.UnversionedAsk{Rel: "main/drafts/same.md", Ignored: true}, nil},
		{storage.UnversionedAsk{Rel: "main/loose.md", Ignored: true}, []string{"? main/loose.md"}},
		{storage.UnversionedAsk{In: storage.In("main/drafts"), Ignored: true}, []string{"! main/drafts/hidden.md", "M main/drafts/kept.md"}},
		{storage.UnversionedAsk{In: storage.In("main/drafts")}, []string{"M main/drafts/kept.md"}},
	} {
		got, err := h.Unversioned(t.Context(), c.ask)
		var show []string
		for _, u := range got {
			show = append(show, string(u.How)+" "+u.Rel)
		}
		slices.Sort(show)
		if err != nil || !slices.Equal(show, c.want) {
			t.Errorf("Unversioned(%+v): %q %v, want %q", c.ask, show, err, c.want)
		}
	}
}

// Git goes past a folder it can't open, and past the files it tracks in one it
// can list and not go into: a strict ask fails where it goes into it (naming
// the folder it can't open), any other leaves it out untold; git's other warnings (here of a
// .gitignore it can't read) are no folder's.
func TestGitstoreUnversionedStrictNamesAFolderItCantOpen(t *testing.T) {
	t.Parallel()
	h, _ := historyGitMake(t, storagetest.Rules(), []storagetest.HistoryStep{
		{User: "alice", Message: "first", At: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC), Put: map[string]string{"main/shut/kept.md": "a\n", "ops/listed/kept.md": "a\n"}},
	}, map[string]string{"main/shut/kept.md": "a changed\n", "ops/listed/kept.md": "a changed\n", "ops/new.md": "x\n", "main/shut/new.md": "x\n", "main/new.md": "x\n", "dev/new.md": "x\n", "dev/.gitignore": "none\n"})
	root := h.(*Store).root
	modetest.Unreadable(t, filepath.Join(root, "main", "shut"))
	modetest.Unreadable(t, filepath.Join(root, "dev", ".gitignore"))
	modetest.Unreadable(t, filepath.Join(root, "ops", "listed"))
	if err := os.Chmod(filepath.Join(root, "ops", "listed"), 0o444); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		ask     storage.UnversionedAsk
		files   []string
		folders []string
		entries int
	}{
		{storage.UnversionedAsk{In: storage.Under("main"), Strict: true}, []string{"main/new.md"}, []string{"main/shut"}, 2},
		{storage.UnversionedAsk{In: storage.Under("ops"), Strict: true}, []string{"ops/new.md"}, nil, 1},
		{storage.UnversionedAsk{In: storage.In("ops"), Strict: true}, []string{"ops/new.md"}, nil, 0},
		{storage.UnversionedAsk{In: storage.Under("ops")}, []string{"ops/new.md"}, nil, 0},
		{storage.UnversionedAsk{In: storage.Whole(), Strict: true}, []string{"dev/.gitignore", "dev/new.md", "main/new.md", "ops/new.md"}, []string{"main/shut"}, 3},
		{storage.UnversionedAsk{In: storage.Under("main")}, []string{"main/new.md"}, nil, 0},
		{storage.UnversionedAsk{In: storage.In("main"), Strict: true}, []string{"main/new.md"}, nil, 0},
		{storage.UnversionedAsk{In: storage.Under("dev"), Strict: true}, []string{"dev/.gitignore", "dev/new.md"}, nil, 0},
	} {
		got, err := h.Unversioned(t.Context(), c.ask)
		var files, folders []string
		entries := 0
		for _, u := range got {
			files = append(files, u.Rel)
		}
		var sk *storage.Skipped
		if errors.As(err, &sk) {
			folders, entries = sk.Folders, len(sk.Entries)
			if len(sk.Files) != entries-len(folders) || len(sk.Files) > 0 && sk.Files[0] != "ops/listed/kept.md" && sk.Files[0] != "main/shut/kept.md" {
				t.Errorf("Unversioned(%+v) names the files %q of the entries %q", c.ask, sk.Files, sk.Entries)
			}
		}
		if !slices.Equal(files, c.files) || !slices.Equal(folders, c.folders) || entries != c.entries || (err != nil) != (c.entries > 0) {
			t.Errorf("Unversioned(%+v): %q, %v; want %q, past %q (%d entries)", c.ask, files, err, c.files, c.folders, c.entries)
		}
	}
}

// One file git can't look for (new or ignored, in a folder it can go into and
// not list) or look at (in one it can list and not go into) is an error, never
// "as committed"; what it tracks and can look at is answered all the same, and
// so is what it lists though its index lacks it (git rm --cached). Nor is one
// "as committed" where git can't say whether it tracks it. Not parallel: it
// sets PATH.
func TestGitstoreUnversionedOfAFileItCantLookFor(t *testing.T) {
	h, _ := historyGitMake(t, storagetest.Rules(), []storagetest.HistoryStep{
		{User: "alice", Message: "first", At: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC), Put: map[string]string{"main/in/same.md": "a\n", "main/in/changed.md": "a\n", "main/in/dropped.md": "a\n", "main/listed/same.md": "a\n"}},
	}, map[string]string{"main/in/changed.md": "b\n", "main/in/new.md": "x\n", "main/in/ignored.md": "x\n", ".gitignore": "ignored.md\n"})
	historyGitRun(t, h.(*Store).root, "alice", time.Now(), "rm", "-q", "--cached", "main/in/dropped.md")
	for folder, mode := range map[string]os.FileMode{"in": 0o300, "listed": 0o444} {
		dir := filepath.Join(h.(*Store).root, "main", folder)
		modetest.Unreadable(t, dir)
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
	}
	for rel, want := range map[string]struct {
		files int
		told  bool
	}{
		"main/in/same.md": {0, true}, "main/in/changed.md": {1, true}, "main/in/dropped.md": {1, true},
		"main/in/new.md": {0, false}, "main/in/ignored.md": {0, false}, "main/listed/same.md": {0, false},
	} {
		got, err := h.Unversioned(t.Context(), storage.UnversionedAsk{Rel: rel, Ignored: true})
		if len(got) != want.files || (err == nil) != want.told {
			t.Errorf("%s: %+v, %v; want %d, told %v", rel, got, err, want.files, want.told)
		}
	}
	historyCountedGit(t, "ls-files", "exit 1")
	if got, err := h.Unversioned(t.Context(), storage.UnversionedAsk{Rel: "main/in/new.md"}); len(got) != 0 || err == nil || !strings.Contains(err.Error(), "ls-files") {
		t.Errorf("ls-files failing: %+v, %v; want its failure", got, err)
	}
}

// Whatever git's status could take for a pattern in a name, and whichever
// file names the rule (a nested .gitignore, .git/info/exclude, the
// configured excludes file), only the ignored files are told.
func TestGitstoreUnversionedTellsIgnoredFilesOfOddNames(t *testing.T) {
	t.Parallel()
	odd := []string{"!bang.md", ":(glob)x.md", ":colon.md", "a b.md", " lead.md", "[ab].md", "star*.md", "Übersicht ✓.md"}
	files := map[string]string{"main/drafts/.gitignore": "*.md\n", "main/a.md": "x\n", "main/excluded.md": "x\n", "main/global.md": "x\n"}
	for _, name := range odd {
		files["main/drafts/"+name], files["main/"+name], files[name] = "x\n", "x\n", "x\n" // at the top as in a space's own store
	}
	h, _ := historyGitMake(t, storagetest.Rules(), nil, files)
	root := h.(*Store).root
	historyGitWrite(t, root, ".git/info/exclude", "excluded.md\n")
	historyGitWrite(t, root, ".git/global", "global.md\n")
	historyGitRun(t, root, "x", time.Now(), "config", "core.excludesFile", filepath.Join(root, ".git/global"))
	want := map[string]storage.How{"main/a.md": storage.Untracked, "main/excluded.md": storage.Ignored, "main/global.md": storage.Ignored}
	for _, name := range odd {
		want["main/drafts/"+name], want["main/"+name] = storage.Ignored, storage.Untracked
	}
	for rel, how := range want {
		got, err := h.Unversioned(t.Context(), storage.UnversionedAsk{Rel: rel, Ignored: true})
		if err != nil || len(got) != 1 || got[0].Rel != rel || got[0].How != how {
			t.Errorf("%q: %+v %v, want %c", rel, got, err, how)
		}
	}
	for _, name := range odd {
		got, err := h.Unversioned(t.Context(), storage.UnversionedAsk{Rel: name, Ignored: true})
		if err != nil || len(got) != 1 || got[0].Rel != name || got[0].How != storage.Untracked {
			t.Errorf("%q at the top: %+v %v", name, got, err)
		}
	}
	got, err := h.Unversioned(t.Context(), storage.UnversionedAsk{In: storage.In("main", "main/drafts"), Ignored: true})
	for _, u := range got {
		if how, is := want[u.Rel]; is && how != u.How {
			t.Errorf("%q among its folder's: %c, want %c", u.Rel, u.How, how)
		}
		delete(want, u.Rel)
	}
	if err != nil || len(want) > 0 {
		t.Errorf("not told of the folders: %v %v", want, err)
	}
}
