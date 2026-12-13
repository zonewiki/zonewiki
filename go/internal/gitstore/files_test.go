package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// gitFilesWiki: alice's and bob's uploads, bob's folder of them a link to
// alice's, a link to alice's file in the shared uploads, a folder and a
// pipe at an upload's name.
func gitFilesWiki(t *testing.T) *Store {
	t.Helper()
	alice, bob := "spaces/~/alice/_assets", "spaces/~/bob"
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{alice + "/secret.png": "alice's", bob + "/p.md": "# P\n",
		"_assets/logo.png": "png", "_assets/dir.png/x.md": "a folder at an upload's name", "notes/x.pdf": "pdf", "notes/.git": "gitdir: elsewhere"})
	for link, to := range map[string]string{bob + "/_assets": filepath.Join(st.root, alice), "_assets/linked.png": filepath.Join(st.root, alice, "secret.png"),
		"_assets/dangling.png": filepath.Join(st.root, "none")} {
		if err := os.Symlink(to, filepath.Join(st.root, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(st.root, "_assets", "pipe.png"), 0o644); err != nil {
		t.Fatal(err)
	}
	return st
}

// A rel with a link on the way, there or not (a write by its path would
// go into alice's folder), live or dangling (dave's uploads a link to
// erin's not made yet, a space's folder a link out of the wiki to nothing),
// a link to a file or through one, a chain of links, or a link at its
// place, there or dangling, is an error to Stat and Open,
// never "not there"; so is a folder or a pipe at a file's name (the pipe
// opened without waiting).
func TestGitstoreFilesGoThroughNoLink(t *testing.T) {
	t.Parallel()
	st, ctx := gitFilesWiki(t), context.Background()
	if err := os.MkdirAll(filepath.Join(st.root, "spaces", "~", "dave"), 0o777); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(outsideFile, []byte("outside"), 0o666); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{"spaces/~/dave/_assets": filepath.Join(st.root, "spaces", "~", "erin", "_assets"),
		"spaces/dev": "/nonexistent-outside", "spaces/~/tofile": outsideFile, "spaces/~/throughfile": filepath.Join(outsideFile, "x"),
		"spaces/~/chain": "tofile", "spaces/~/bob/tofile": filepath.Join(st.root, "notes", "x.pdf")} {
		if err := os.Symlink(to, filepath.Join(st.root, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{"spaces/~/bob/_assets/secret.png", "spaces/~/bob/_assets/new.png", "spaces/~/dave/_assets/new.png",
		"spaces/dev/_assets/x.png", "_assets/linked.png", "_assets/dangling.png", "_assets/dir.png", "_assets/pipe.png",
		"spaces/~/tofile/_assets/x.png", "spaces/~/throughfile/_assets/x.png", "spaces/~/chain/_assets/x.png", "spaces/~/bob/tofile/x.md"} {
		if info, err := st.Files().Stat(ctx, rel); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Stat %s: %+v, %v; want an error that isn't ErrNotExist", rel, info, err)
		}
		done := make(chan error, 1)
		go func() {
			f, err := st.Files().Open(ctx, rel)
			if f != nil {
				f.Close()
			}
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil || errors.Is(err, storage.ErrNotExist) {
				t.Errorf("Open %s: %v; want an error that isn't ErrNotExist", rel, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("Open %s waits", rel)
		}
	}
	if f, err := st.Files().Open(ctx, "spaces/~/alice/_assets/secret.png"); err != nil {
		t.Errorf("alice's own file: %v", err)
	} else {
		f.Close()
	}
}

// List of a folder that is a link is an error, never none; in a folder,
// List names regular files only (no link, folder or pipe).
func TestGitstoreFilesListNoLink(t *testing.T) {
	t.Parallel()
	st, ctx := gitFilesWiki(t), context.Background()
	if infos, err := st.Files().List(ctx, "spaces/~/bob/_assets"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("List of a linked folder: %v, %v; want an error", infos, err)
	}
	infos, err := st.Files().List(ctx, "_assets")
	var got []string
	for _, info := range infos {
		got = append(got, info.Rel)
	}
	if err != nil || !slices.Equal(got, []string{"_assets/logo.png"}) {
		t.Errorf("List _assets: %q, %v; want logo.png alone", got, err)
	}
	if infos, err := st.Files().List(ctx, "notes/x.pdf"); err != nil || infos != nil {
		t.Errorf("List of a file: %v, %v; want none (nothing lies in it)", infos, err)
	}
}

// List of a folder with a link on the way, to a folder (alice's uploads
// listed under bob's name), to a file or to nothing, is an error, never
// none; a folder under a file or not there is none.
func TestGitstoreFilesListNoLinkOnWay(t *testing.T) {
	t.Parallel()
	st, ctx := gitFilesWiki(t), context.Background()
	for link, to := range map[string]string{"spaces/~/carol": filepath.Join(st.root, "spaces", "~", "alice"),
		"spaces/dev": filepath.Join(st.root, "notes", "x.pdf"), "spaces/ops": "/nonexistent-outside"} {
		if err := os.Symlink(to, filepath.Join(st.root, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}
	for _, folder := range []string{"spaces/~/carol/_assets", "spaces/dev/_assets", "spaces/ops/_assets"} {
		if infos, err := st.Files().List(ctx, folder); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("List %s: %v, %v; want an error that isn't ErrNotExist", folder, infos, err)
		}
	}
	if err := os.WriteFile(filepath.Join(st.root, "spaces", "~", "frank"), []byte("a file"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"spaces/~/frank/_assets", "spaces/~/erin/_assets"} {
		if infos, err := st.Files().List(ctx, folder); err != nil || infos != nil {
			t.Errorf("List %s: %v, %v; want none", folder, infos, err)
		}
	}
}

// A rel not there under real folders, or under a regular file on the way,
// is "not there" to Stat and Open.
func TestGitstoreFilesPlainMissingIsNotThere(t *testing.T) {
	t.Parallel()
	st, ctx := gitFilesWiki(t), context.Background()
	for _, rel := range []string{"_assets/none.png", "spaces/~/erin/_assets/x.png", "spaces/~/bob/_assets.png", "notes/x.pdf/x.md", "notes/x.pdf/_assets/x.png"} {
		if info, err := st.Files().Stat(ctx, rel); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Stat %s: %+v, %v; want ErrNotExist", rel, info, err)
		}
		f, err := st.Files().Open(ctx, rel)
		if f != nil {
			f.Close()
		}
		if !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Open %s: %v; want ErrNotExist", rel, err)
		}
	}
}

// Entries hands out a link as one, of no size, and goes into no folder
// through one; a pipe is a file of its kind; a folder below the top that
// can't be read is a Skipped naming it, all else handed out; a .git file
// (an inner repository's) is git's, not handed out.
func TestGitstoreFilesEntriesNameLinks(t *testing.T) {
	t.Parallel()
	st, ctx := gitFilesWiki(t), context.Background()
	gitstoreLocked(t, st, "spaces/~/carol/_assets")
	got := map[string]storage.Kind{}
	err := st.Files().Entries(ctx, storage.Whole(), func(e storage.Entry) bool {
		got[e.Rel] = e.Kind
		if e.Kind == storage.KindLink && e.Size != 0 {
			t.Errorf("%s: a link of size %d", e.Rel, e.Size)
		}
		return true
	})
	want := map[string]storage.Kind{"spaces/~/alice/_assets/secret.png": storage.KindUpload, "spaces/~/bob/p.md": storage.KindPage,
		"spaces/~/bob/_assets": storage.KindLink, "_assets/logo.png": storage.KindUpload, "_assets/dir.png/x.md": storage.KindUpload,
		"_assets/linked.png": storage.KindLink, "_assets/dangling.png": storage.KindLink, "_assets/pipe.png": storage.KindUpload,
		"notes/x.pdf": storage.KindOther}
	var sk *storage.Skipped
	if !errors.As(err, &sk) || !slices.Equal(sk.Folders, []string{"spaces/~/carol/_assets"}) {
		t.Errorf("err %v; want a Skipped naming carol's folder", err)
	}
	if len(got) != len(want) {
		t.Errorf("%v; want %v", got, want)
	}
	for rel, k := range want {
		if got[rel] != k {
			t.Errorf("%s: kind %d, want %d", rel, got[rel], k)
		}
	}
}

// A rel in the scope whose name CleanRel refuses below the top (a list's
// folder "git~1", a file "ZONE~1": some disk reads them as the store's
// own) is never handed out, and Entries says it didn't see all: a Skipped
// naming it, a folder among its Folders; so is an inner repository's
// .git (a folder holding one is never empty). The top's own .git, and one
// out of the scope, are git's or not asked of: not named.
func TestGitstoreFilesEntriesNameWhatTheStoreWontName(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"_tasks/lists/git~1/tasks.json": "[]", "_tasks/lists/shop/tasks.json": "[]",
		"_tasks/lists/shop/ZONE~1": "x", "notes/.git/config": "an inner repository", "other/git~2/x.md": "# X\n"})
	var got []string
	err := st.Files().Entries(context.Background(), storage.Under("_tasks/lists", "notes"), func(e storage.Entry) bool {
		got = append(got, e.Rel)
		return true
	})
	var sk *storage.Skipped
	if !errors.As(err, &sk) || len(sk.Entries) != 3 || !slices.Equal(slices.Sorted(slices.Values(sk.Folders)), []string{"_tasks/lists/git~1", "notes/.git"}) {
		t.Errorf("err %v; want a Skipped naming git~1, ZONE~1 and notes/.git, the folders among its folders", err)
	}
	if slices.Sort(got); !slices.Equal(got, []string{"_tasks/lists/shop/tasks.json"}) {
		t.Errorf("handed out %q", got)
	}
}

// Entries walks from the scope's folders, never reading what lies above
// them: a scope under a top that can't be listed is seen whole, while the
// whole wiki's fails; a scope under a folder that isn't there, or under
// a file, sees nothing and says nothing; one at or under a link sees
// nothing and says so (a Skipped naming the link: settled point 2 of the
// B6.2 design), as what the link reaches isn't read.
func TestGitstoreFilesEntriesWalkFromTheScope(t *testing.T) {
	st, ctx := gitFilesWiki(t), context.Background()
	list := func(in storage.Scope) ([]string, error) {
		var got []string
		err := st.Files().Entries(ctx, in, func(e storage.Entry) bool { got = append(got, e.Rel); return true })
		slices.Sort(got)
		return got, err
	}
	for _, in := range []storage.Scope{storage.Under("spaces/none/x"), storage.Under("notes/x.pdf/y")} {
		if got, err := list(in); err != nil || len(got) != 0 {
			t.Errorf("%+v: %q, %v; want nothing", in, got, err)
		}
	}
	for _, in := range []storage.Scope{storage.Under("spaces/~/bob/_assets"), storage.In("spaces/~/bob/_assets"), storage.Under("spaces/~/bob/_assets/sub")} {
		var sk *storage.Skipped
		if got, err := list(in); !errors.As(err, &sk) || !slices.Equal(sk.Folders, []string{"spaces/~/bob/_assets"}) || len(got) != 0 {
			t.Errorf("%+v: %q, %v; want a Skipped naming the link", in, got, err)
		}
	}
	gitstoreLocked(t, st, "spaces/~/carol")
	if got, err := list(storage.Under("spaces/~/carol/_assets")); !errors.As(err, new(*storage.Skipped)) || len(got) != 0 {
		t.Errorf("under a folder it can't go into: %q, %v; want a Skipped", got, err)
	}
	if err := os.Chmod(st.root, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(st.root, 0o755) })
	if _, err := os.ReadDir(st.root); err == nil {
		t.Skip("the process reads what it may not (root): drop DAC_OVERRIDE and DAC_READ_SEARCH")
	}
	if got, err := list(storage.Under("spaces/~/alice")); err != nil || !slices.Equal(got, []string{"spaces/~/alice/_assets/secret.png"}) {
		t.Errorf("under the top it can't list: %q, %v", got, err)
	}
	if _, err := list(storage.Whole()); err == nil {
		t.Error("the whole wiki, its top unlisted: no error")
	}
}

// A file a link takes the place of, and a folder on the way to it that a
// link takes the place of, again and again while it is opened (between
// the store's look and its open), never has a file outside read: Open
// opens the file in the wiki's own folder that it judged, or fails.
func TestGitstoreFilesOpenNoLinkSwappedIn(t *testing.T) {
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"_assets/a.png": "mine", "spaces/dev/_assets/b.png": "mine"})
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "b.png"), []byte("secret"), 0o666); err != nil {
		t.Fatal(err)
	}
	file, dir, kept := filepath.Join(st.root, "_assets", "a.png"), filepath.Join(st.root, "spaces", "dev", "_assets"), filepath.Join(st.root, "kept")
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		link, fresh := filepath.Join(st.root, "l"), filepath.Join(st.root, "f")
		for !stop.Load() {
			_ = os.Symlink(filepath.Join(outside, "b.png"), link)
			_ = os.Rename(link, file)
			_ = os.WriteFile(fresh, []byte("mine"), 0o666)
			_ = os.Rename(fresh, file)
			_ = os.Rename(dir, kept)
			_ = os.Symlink(outside, dir)
			_ = os.Remove(dir)
			_ = os.Rename(kept, dir)
		}
	}()
	defer func() { stop.Store(true); <-done }()
	ctx := context.Background()
	for end, opens := time.Now().Add(time.Second), 0; time.Now().Before(end); opens++ {
		for _, rel := range []string{"_assets/a.png", "spaces/dev/_assets/b.png"} {
			f, err := st.Files().Open(ctx, rel)
			if err != nil {
				continue
			}
			if text := gitFilesRead(t, f); text != "mine" {
				t.Fatalf("%s read %q through a link swapped in, after %d opens", rel, text, opens)
			}
		}
	}
}

// gitFilesRead: f's bytes, f closed.
func gitFilesRead(t *testing.T, f storage.File) string {
	t.Helper()
	defer f.Close()
	b := make([]byte, 64)
	n, _ := f.Read(b)
	return string(b[:n])
}

// A folder that can be listed but whose entries can't be looked at (read
// but no search permission): List, its folder opened and read, fails on the
// entry it can't look at, never leaving it out as not there; Entries names
// it in a Skipped (its Info's error other than ENOENT), never a whole walk.
func TestGitstoreFilesUnlookableEntryIsAnError(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"_assets/a.png": "png", "notes.md": "# N\n"})
	dir := filepath.Join(st.root, "_assets")
	if err := os.Chmod(dir, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if _, err := os.Lstat(filepath.Join(dir, "a.png")); err == nil {
		t.Skip("the entry is looked at anyway (root with DAC_READ_SEARCH)")
	}
	ctx := context.Background()
	if infos, err := st.Files().List(ctx, "_assets"); err == nil {
		t.Errorf("List of a folder whose entry can't be looked at: %v, nil; want an error", infos)
	}
	var seen []string
	err := st.Files().Entries(ctx, storage.Whole(), func(e storage.Entry) bool { seen = append(seen, e.Rel); return true })
	var sk *storage.Skipped
	if !errors.As(err, &sk) || len(sk.Entries) != 1 || slices.Contains(seen, "_assets/a.png") || !slices.Contains(seen, "notes.md") {
		t.Errorf("Entries past an entry it can't look at: %q, %v; want notes.md and a Skipped of one", seen, err)
	}
}
