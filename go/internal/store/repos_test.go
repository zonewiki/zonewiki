package store

// Two git repositories in one Store (a store per space, the keys main
// and dev, sibling folders of the wiki's): what is one repository's
// (repo) stays its own, and what is the wiki's (CommitMu, the prune's
// mark, the aside folder) is one.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// perRepoStore: a store with git whose wiki is kept in two repositories,
// main and dev (in that order), each folder holding an index.md of its
// own; neither made nor set up yet (oneWaySetUp) where setUp is false. A
// started wiki's folder, whose table is then the test's own (SplitStores).
// dev has its space's file, open; both are on the list of the repositories
// Zonewiki made.
func perRepoStore(t *testing.T, setUp bool) (st *Store, main, dev *repo) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || openStore != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	st = startedStore(t, nil)
	space := st.StatePath(people.SpaceFilesDir, "dev")
	if err := os.MkdirAll(filepath.Dir(space), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(space, []byte("members = alice:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st.StartSettings(st.Settings())
	st.Cfg.Caps.History = true
	st.SplitStores([]storage.StoreKey{"main", "dev"})
	reposListedIn(t, st.Cfg.Data, "main", "dev")
	st.repos.namesRefused = false // as a start leaves it: another store's name is replaced
	main, dev = st.repoOf("main"), st.repoOf("dev")
	for _, r := range []*repo{main, dev} {
		if err := os.MkdirAll(r.dir(), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(r.dir(), "index.md"), []byte("# "+string(r.key)+"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if setUp {
		oneWaySetUp(t, st)
	}
	return st, main, dev
}

// perRepoLand: l landed in r through the git store at r's folder, as
// the wiki's store lands it (gitOptions).
func perRepoLand(st *Store, r *repo, l storage.Landing) (storage.Landed, error) {
	s, err := gitstore.Open(r.dir(), storage.NameRules{Page: func(string) bool { return true }}, gitstore.Options{})
	if err != nil {
		return storage.Landed{}, err
	}
	return s.With(st.gitOptions(nil, r.key)).Land(context.Background(), l)
}

// The table: a rel reaches its space's repository, the rel inside it
// handed back; one in no space is no one's, and asks for no repository.
func TestPerRepoAtMapsThroughStoreOf(t *testing.T) {
	t.Parallel()
	st, main, dev := perRepoStore(t, false)
	for rel, want := range map[string]*repo{"main/a/b.md": main, "dev/idea.md": dev} {
		r, inner, ok := st.repoAt(rel)
		if !ok || r != want || r.wikiRel(inner) != rel {
			t.Errorf("repoAt(%q) = %v %q %v", rel, r, inner, ok)
		}
	}
	if r, _, ok := st.repoAt("index.md"); ok || r != nil {
		t.Errorf("a rel at the top: %v %v, want no one's", r, ok)
	}
	if dev.dir() != filepath.Join(st.Cfg.Data, "dev") || st.repoOf("").dir() != st.Cfg.Data {
		t.Errorf("folders: dev %s, \"\" %s", dev.dir(), st.repoOf("").dir())
	}
}

// Set up, committer and NoRepository are each repository's: one set up
// is no answer for the other, and the wiki's folder gets none.
func TestPerRepoSetUpCommitterAndNoRepository(t *testing.T) {
	t.Parallel()
	st, main, dev := perRepoStore(t, false)
	oneWayRepos(t, dev)
	dev.foundSetUp()
	if none, err := dev.noRepositoryIn(dev.dir()); none || err != nil {
		t.Errorf("dev after its set up: none %v, %v", none, err)
	}
	if none, err := main.noRepositoryIn(main.dir()); !none || err != nil {
		t.Errorf("main, not set up, beside dev set up: none %v, %v; want none", none, err)
	}
	oneWaySetUp(t, st)
	for _, r := range []*repo{main, dev} {
		if name := strings.TrimSpace(r.RunGit("config", "user.name").Stdout); name != "Zonewiki" {
			t.Errorf("%s: committer %q", r.key, name)
		}
		files := r.RunGit("ls-files").Stdout
		if files != "index.md\n.gitignore\n" && files != ".gitignore\nindex.md\n" {
			t.Errorf("%s: tracked %q, want its own files alone", r.key, files)
		}
		if none, err := r.noRepositoryIn(r.dir()); none || err != nil {
			t.Errorf("%s: none %v, %v", r.key, none, err)
		}
	}
	if there, err := os.Lstat(filepath.Join(st.Cfg.Data, ".git")); !os.IsNotExist(err) {
		t.Errorf("the wiki's folder got a .git: %v %v", there, err)
	}
}

// A repository's .git that can't be looked at is an error of its
// NoRepository, of whether any is there, and of the start, never "none
// there"; the other repository's answer stays its own.
func TestPerRepoUnreadableGitIsNoNone(t *testing.T) {
	t.Parallel()
	st, main, dev := perRepoStore(t, false)
	oneWayRepos(t, dev)
	dev.foundSetUp()
	if err := os.Symlink(filepath.Join(st.Cfg.Data, "nowhere"), filepath.Join(main.dir(), ".git")); err != nil {
		t.Fatal(err)
	}
	if none, err := main.noRepositoryIn(main.dir()); err == nil {
		t.Errorf("main's .git can't be looked at: none %v, no error", none)
	}
	if none, err := dev.noRepositoryIn(dev.dir()); none || err != nil {
		t.Errorf("dev beside it: none %v, %v", none, err)
	}
	if there, err := st.anyRepository(); err == nil {
		t.Errorf("anyRepository: %v, no error", there)
	}
	if err := st.GitSetup(); err == nil {
		t.Error("GitSetup with main's .git unreadable: no error")
	}
}

// A stale index lock is each repository's: the start removes an old one
// in dev and leaves main's young one, whose commits keep failing.
func TestPerRepoStaleIndexLock(t *testing.T) {
	t.Parallel()
	st, main, dev := perRepoStore(t, true)
	for r, age := range map[*repo]time.Duration{main: 10 * time.Second, dev: 2 * time.Minute} {
		lock := filepath.Join(r.dir(), ".git", "index.lock")
		if err := os.WriteFile(lock, nil, 0o666); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(lock, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.GitSetup(); err != nil { // the next start
		t.Fatal(err)
	}
	text := "# changed\n"
	for r, left := range map[*repo]bool{main: true, dev: false} {
		_, statErr := os.Stat(filepath.Join(r.dir(), ".git", "index.lock"))
		_, err := perRepoLand(st, r, storage.Landing{Message: "m", Writes: []storage.Write{{Rel: "index.md", Text: &text}}})
		if (statErr == nil) != left || (err != nil) != left {
			t.Errorf("%s: lock left %v, landing's error %v; want left %v and a failed landing with it", r.key, statErr == nil, err, left)
		}
	}
}

// Pack counters are each repository's; PackingNow and Busy are any's.
func TestPerRepoPackCountersAndBusy(t *testing.T) {
	t.Parallel()
	st, main, dev := perRepoStore(t, false)
	for range 3 {
		main.packSoon()
	}
	if main.packing.Commits != 3 || dev.packing.Commits != 0 || st.Packing.Commits != 0 {
		t.Errorf("commits: main %d, dev %d, \"\" %d", main.packing.Commits, dev.packing.Commits, st.Packing.Commits)
	}
	if st.PackingNow() || (gitSide{st}).Busy() {
		t.Error("busy with no pack running")
	}
	dev.packing.Lock()
	dev.packing.Running = true
	dev.packing.Unlock()
	if !st.PackingNow() || !(gitSide{st}).Busy() || main.packing.Claim() == false {
		t.Error("dev's pack running: PackingNow or Busy false, or main's pack not to be had")
	}
	if dev.packing.Claim() {
		t.Error("dev's pack claimed twice")
	}
	endPack(main)
	endPack(dev)
}

// Drafts are each repository's: index.md drafted in both, by its wiki
// rel, is two notes; one forgotten leaves the other.
func TestPerRepoDrafts(t *testing.T) {
	t.Parallel()
	st, main, dev := perRepoStore(t, true)
	st.NoteDraft(filepath.Join(main.dir(), "index.md"), "alice")
	st.NoteDraft(filepath.Join(dev.dir(), "index.md"), "bob")
	for rel, want := range map[string]string{"main/index.md": "alice", "dev/index.md": "bob"} {
		if w, err := st.Writer(rel); w != want || err != nil {
			t.Errorf("Writer(%s) = %q, %v; want %s", rel, w, err, want)
		}
	}
	all, err := st.Drafts()
	if err != nil || len(all) != 2 || all["main/index.md"].Writer() != "alice" || all["dev/index.md"].Rel != "dev/index.md" {
		t.Errorf("Drafts = %v, %v", all, err)
	}
	st.ForgetDrafts("dev/index.md")
	if w, err := st.Writer("dev/index.md"); w != "" || err != nil {
		t.Errorf("dev's forgotten: %q, %v", w, err)
	}
	if w, err := st.Writer("main/index.md"); w != "alice" || err != nil {
		t.Errorf("main's beside dev's forgotten: %q, %v", w, err)
	}
	// A rel no repository keeps: its writer can't be told, not "none".
	if _, err := st.Writer("index.md"); err == nil {
		t.Error("Writer of a rel no one's: no error")
	}
}

// A landing in dev sets its old files aside in the wiki's .zone/aside,
// never in dev's folder, and a take-back puts them back from there:
// with no folder to be had there, the landing is refused, nothing
// written; with one, a write that fails after the first takes it back.
func TestPerRepoAsidesInTheWikisZone(t *testing.T) {
	t.Parallel()
	st, _, dev := perRepoStore(t, true)
	aside := filepath.Join(st.Cfg.Data, people.StateDirName, "aside")
	if err := os.WriteFile(aside, nil, 0o666); err != nil { // no folder to be made there
		t.Fatal(err)
	}
	text := "# changed\n"
	write := []storage.Write{{Rel: "index.md", Text: &text}}
	if _, err := perRepoLand(st, dev, storage.Landing{Message: "m", Writes: write}); err == nil || !strings.Contains(err.Error(), "set aside") {
		t.Errorf("landing with the wiki's aside folder not to be had: %v, want refused", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dev.dir(), "index.md")); string(b) != "# dev\n" {
		t.Errorf("dev's index.md after the refusal: %q", b)
	}
	if err := os.Remove(aside); err != nil {
		t.Fatal(err)
	}
	// A folder where the second write's file goes, with a file in it: its
	// placing fails, root's too, after index.md's was set aside.
	if err := os.MkdirAll(filepath.Join(dev.dir(), "full.md", "in"), 0o777); err != nil {
		t.Fatal(err)
	}
	_, err := perRepoLand(st, dev, storage.Landing{Message: "m", Writes: append(write, storage.Write{Rel: "full.md", Text: &text})})
	if err == nil || !strings.Contains(err.Error(), "write 1,") { // placed: index.md's set aside before
		t.Fatalf("a write onto a folder: %v, want its placing failed", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dev.dir(), "index.md")); string(b) != "# dev\n" {
		t.Errorf("dev's index.md after the take-back: %q", b)
	}
	if _, err := os.Lstat(filepath.Join(dev.dir(), people.StateDirName)); !os.IsNotExist(err) {
		t.Errorf("dev's folder got a %s: %v", people.StateDirName, err)
	}
	if left, _ := os.ReadDir(aside); len(left) != 0 {
		t.Errorf("asides left after the take-back: %v", left)
	}
}

// perRepoOldBlob: a blob in r nothing reaches, three weeks old.
// A commit of 20 pages first: a prune refuses where more than a tenth of
// the objects reach nothing.
func perRepoOldBlob(t *testing.T, st *Store, r *repo) string {
	t.Helper()
	var writes []storage.Write
	for i := range 20 {
		text := fmt.Sprintf("# Page %d\n", i)
		writes = append(writes, storage.Write{Rel: fmt.Sprintf("p%d.md", i), Text: &text})
	}
	if _, err := perRepoLand(st, r, storage.Landing{Message: "Pages", Writes: writes}); err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(r.gitRepo().RunGitIn(time.Minute, "nothing reaches this in "+string(r.key)+"\n", "hash-object", "-w", "--stdin").Stdout)
	then := time.Now().Add(-gitrepo.PruneAfter - 7*24*time.Hour)
	if err := os.Chtimes(filepath.Join(r.dir(), ".git", "objects", id[:2], id[2:]), then, then); err != nil {
		t.Fatal(err)
	}
	return id
}

// perRepoHas: whether r still has the object id.
func perRepoHas(r *repo, id string) bool { return r.RunGit("cat-file", "-e", id).Code == 0 }

// One prune pass prunes every repository and writes the one mark after;
// a repository with no .git has nothing to prune and cuts nothing; a
// pass cut after the first (the second's .git can't be looked at, or a
// pass not over all of them) writes none, so the next start prunes all
// again. A repository whose objects another one needs is left as it is, said
// once, and holds up nothing: but for a worktree of it, whose HEAD git reads
// itself. Where what one reads can't be told, a .git that leads nowhere
// too, or the wiki's list can't be read, none is pruned.
func TestPerRepoPrunePassOneMark(t *testing.T) { // not in parallel: it reads the log
	for _, cut := range []string{"", "gone", "unreadable", "not whole", "linked objects", "alternates", "worktree", "untold", "list unread"} {
		t.Run(cut, func(t *testing.T) {
			st, main, dev := perRepoStore(t, true)
			if err := st.TakeFolderLock(); err != nil {
				t.Skip("no folder lock here:", err)
			}
			t.Cleanup(func() { st.folderLock.Close() })
			oldMain, oldDev := perRepoOldBlob(t, st, main), perRepoOldBlob(t, st, dev)
			devGit, objects := filepath.Join(dev.dir(), ".git"), filepath.Join(main.dir(), ".git", "objects")
			alternates := func(text string) error {
				return os.WriteFile(filepath.Join(devGit, "objects", "info", "alternates"), []byte(text+"\n"), 0o600)
			}
			var err error
			switch cut {
			case "linked objects":
				err = errors.Join(os.RemoveAll(filepath.Join(devGit, "objects")), os.Symlink(objects, filepath.Join(devGit, "objects")))
			case "alternates":
				err = alternates(objects)
			case "untold":
				err = alternates(`"` + objects + `"`)
			case "worktree":
				side := filepath.Join(t.TempDir(), "side")
				if res := main.RunGit("worktree", "add", "-q", "--detach", side); res.Code != 0 {
					t.Fatal(res.Stderr)
				}
				err = errors.Join(os.RemoveAll(devGit), os.Rename(filepath.Join(side, ".git"), devGit))
			case "gone":
				if err := os.Rename(devGit, devGit+"-away"); err != nil {
					t.Fatal(err)
				}
			case "unreadable":
				if err := os.Rename(devGit, devGit+"-away"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(st.Cfg.Data, "nowhere"), devGit); err != nil {
					t.Fatal(err)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			repos := takeFolderAllRepos(t, st)
			if cut == "list unread" {
				if err := os.WriteFile(reposListPath(st.Cfg.Data), []byte("no line of it\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			said := finishStderr(t, func() { st.pruneAtStart(repos, cut != "not whole") })
			_, markErr := os.Stat(filepath.Join(st.Cfg.Data, people.StateDirName, prunedFileName))
			lent := cut == "linked objects" || cut == "alternates"
			why := `the space "dev"`
			if cut == "list unread" {
				why = ReposListName + ", line 1,"
			}
			if kept := lent || cut == "untold" || cut == "unreadable" || cut == "list unread"; perRepoHas(main, oldMain) != kept || kept != (strings.Count(said, why) == 1) {
				t.Errorf("main's old blob there %v, want %v; said %s", !kept, kept, said)
			}
			if (cut == "untold" || cut == "list unread") && !perRepoHas(dev, oldDev) {
				t.Error("dev's old blob pruned")
			}
			if cut == "" || cut == "not whole" {
				if perRepoHas(dev, oldDev) {
					t.Errorf("dev's old blob not pruned: %s", said)
				}
			}
			// "alternates": dev's own prune is refused, as most git lists there is main's.
			if want := cut == "" || cut == "gone" || cut == "worktree" || cut == "linked objects"; (markErr == nil) != want {
				t.Errorf("mark written %v, want %v", markErr == nil, want)
			}
		})
	}
}

// The commit lock is one: a landing in main and dev's pack each wait for
// it, so a landing in one repository waits for the other's pack.
func TestPerRepoLandingWaitsForTheOthersPack(t *testing.T) {
	st, main, dev := perRepoStore(t, true)
	if o := st.gitOptions(nil, main.key); o.CommitLock != &st.CommitMu {
		t.Fatal("main lands under a lock of its own")
	}
	if !dev.packing.Claim() {
		t.Fatal("dev's pack not to be had")
	}
	st.CommitMu.Lock()
	packed, landed := make(chan struct{}), make(chan error, 1)
	go func() { dev.packNow(0); close(packed) }()
	text := "# changed\n"
	go func() {
		_, err := perRepoLand(st, main, storage.Landing{Message: "m", Writes: []storage.Write{{Rel: "index.md", Text: &text}}})
		landed <- err
	}()
	select {
	case <-packed:
		t.Error("dev's pack removed its loose objects while a commit ran")
	case err := <-landed:
		t.Errorf("main's landing went on under the held lock: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	st.CommitMu.Unlock()
	<-packed
	if err := <-landed; err != nil {
		t.Fatal(err)
	}
	if st.PackingNow() {
		t.Error("a pack still running after dev's ended")
	}
}

// PackAtStart leaves a repository whose pack already runs to it: main is
// pruned, dev not, and the pass, not whole, writes no mark.
func TestPerRepoPackAtStartLeavesAPackRunning(t *testing.T) {
	st, main, dev := perRepoStore(t, true)
	if err := st.TakeFolderLock(); err != nil {
		t.Skip("no folder lock here:", err)
	}
	t.Cleanup(func() { st.folderLock.Close() })
	oldMain, oldDev := perRepoOldBlob(t, st, main), perRepoOldBlob(t, st, dev)
	if !dev.packing.Claim() {
		t.Fatal("dev's pack not to be had")
	}
	t.Cleanup(func() { endPack(dev) })
	st.PackAtStart()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		main.packing.Lock()
		running := main.packing.Running
		main.packing.Unlock()
		if !running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("main's start pack still running after a minute")
		}
	}
	if perRepoHas(main, oldMain) {
		t.Error("main's old blob not pruned")
	}
	if !perRepoHas(dev, oldDev) {
		t.Error("dev's old blob pruned beside its running pack")
	}
	if _, err := os.Stat(filepath.Join(st.Cfg.Data, people.StateDirName, prunedFileName)); err == nil {
		t.Error("the mark written by a pass that left dev out")
	}
}

// GitSetup makes no repository: a store without one is refused in words,
// and nothing is written in its folder.
func TestGitSetupMakesNoRepository(t *testing.T) {
	t.Parallel()
	st, main, dev := perRepoStore(t, false)
	oneWayRepos(t, main)
	if err := st.GitSetup(); err == nil || !strings.Contains(err.Error(), `"dev" has no repository`) {
		t.Errorf("the start: %v, want a refusal that names dev", err)
	}
	if left, err := os.ReadDir(dev.dir()); err != nil || len(left) != 1 {
		t.Errorf("dev's folder holds %v (%v), want its page alone", left, err)
	}
}

// repoAt makes no repository outside the wiki's: a rel whose store isn't
// one of them is no one's, and who wrote it can't be told.
func TestPerRepoAtRefusesAStoreNotTheWikis(t *testing.T) {
	t.Parallel()
	st, _, _ := perRepoStore(t, false)
	if r, _, ok := st.repoAt("other/index.md"); ok || r != nil {
		t.Errorf("repoAt of a store not the wiki's: %v %v", r, ok)
	}
	if _, err := st.draft("other/index.md", (*gitstore.DraftMap).DraftOf); err == nil {
		t.Error("who wrote a rel of a store not the wiki's: told")
	}
	st.repos.Lock()
	defer st.repos.Unlock()
	if _, made := st.repos.by["other"]; made {
		t.Error("a repository made for a store not the wiki's")
	}
}

// A wiki in two repositories has each read for a user's commit, the
// second too where the first has none (HadUsersBefore names dev's
// carol); one that can't be read is an error, never "no users", whichever
// of the two it is.
func TestPerRepoUsersInHistoryReadsEachRepository(t *testing.T) {
	t.Parallel()
	st, main, dev := perRepoStore(t, true)
	if user, err := st.usersInHistory(); user != "" || err != nil {
		t.Fatalf("Zonewiki's commits only: %q %v", user, err)
	}
	if err := os.WriteFile(filepath.Join(dev.dir(), "idea.md"), []byte("# Idea\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "idea.md"}, {"commit", "-q", "-m", "Idea", "--author=carol <carol@zone>"}} {
		if r := dev.RunGit(args...); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	if user, err := st.usersInHistory(); user != "carol" || err != nil {
		t.Errorf("carol's commit in dev: %q %v", user, err)
	}
	if err := st.HadUsersBefore(); err == nil || !strings.Contains(err.Error(), "carol made changes") {
		t.Errorf("the naming: %v", err)
	}
	for _, broken := range []storage.StoreKey{main.key, dev.key} {
		t.Run(string(broken), func(t *testing.T) {
			st, _, _ := perRepoStore(t, true)
			if err := os.WriteFile(filepath.Join(st.repoOf(broken).dir(), ".git", "HEAD"), []byte("not a ref\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if user, err := st.usersInHistory(); err == nil {
				t.Errorf("%s unreadable: %q, no error", broken, user)
			}
		})
	}
}

// Every start mends a lost pack index in each of the wiki's
// repositories (mendPackIndex): dev's too, the second of two.
func TestPerRepoMendPackIndexMendsEachRepository(t *testing.T) {
	t.Parallel()
	st, _, dev := perRepoStore(t, true)
	if r := dev.RunGit("repack", "-adq"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	idx, _ := filepath.Glob(filepath.Join(dev.dir(), ".git", "objects", "pack", "*.idx"))
	if len(idx) != 1 {
		t.Fatalf("dev's packs: %v", idx)
	}
	if err := os.Remove(idx[0]); err != nil {
		t.Fatal(err)
	}
	if err := st.mendPackIndex(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(idx[0]); err != nil {
		t.Errorf("dev's lone pack not indexed again: %v", err)
	}
}
