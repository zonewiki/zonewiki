package gitstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// bulkPackWrites: n new pages, each its own text.
func bulkPackWrites(n int) []storage.Write {
	w := make([]storage.Write, n)
	for i := range w {
		w[i] = storage.Write{Rel: fmt.Sprintf("bulk/p%03d.md", i), Text: storagetest.Text(fmt.Sprintf("# Page %d\n", i))}
	}
	return w
}

// bulkPackObjects: the repository's loose objects and its packs.
func bulkPackObjects(t *testing.T, st *Store) (loose, packs []string) {
	t.Helper()
	objects := filepath.Join(st.root, ".git", "objects")
	loose, err := filepath.Glob(filepath.Join(objects, "[0-9a-f][0-9a-f]", "*"))
	if err != nil {
		t.Fatal(err)
	}
	packs, err = filepath.Glob(filepath.Join(objects, "pack", "*.pack"))
	if err != nil {
		t.Fatal(err)
	}
	return loose, packs
}

// bulkPackFsck: git fsck's complaint about st's repository, "" when clean.
func bulkPackFsck(t *testing.T, st *Store) string {
	t.Helper()
	if r := st.opts.Git.RunGit("fsck", "--no-dangling", "--no-progress"); r.Code != 0 || r.Stderr != "" {
		return fmt.Sprintf("exit %d: %s", r.Code, r.Stderr)
	}
	return ""
}

// A synced landing of packMin pages or more writes their blobs into one
// pack, synced once, and no loose blob (git syncs each loose object on its
// own); its commit reads whole. One below packMin, or without Sync, adds
// them loose as before.
func TestGitstoreBulkLandingPacksItsBlobs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name      string
		n         int
		sync      bool
		wantPacks int
	}{{"bulk", packMin + 8, true, 1}, {"few", packMin - 1, true, 0}, {"unsynced", packMin + 8, false, 0}} {
		st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n"})
		st.opts.Sync = c.sync
		looseBefore, _ := bulkPackObjects(t, st)
		d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: bulkPackWrites(c.n)})
		if err != nil || len(d.Changed) != c.n || d.Version == "" {
			t.Fatalf("%s: version %q, %d changed, %v", c.name, d.Version, len(d.Changed), err)
		}
		loose, packs := bulkPackObjects(t, st)
		// Without a pack: a blob for each page, its trees and its commit.
		if len(packs) != c.wantPacks || (c.wantPacks == 1 && len(loose)-len(looseBefore) > 3) || (c.wantPacks == 0 && len(loose)-len(looseBefore) < c.n) {
			t.Errorf("%s: %d packs, %d new loose objects", c.name, len(packs), len(loose)-len(looseBefore))
		}
		if bad := bulkPackFsck(t, st); bad != "" {
			t.Errorf("%s: %s", c.name, bad)
		}
	}
}

// A bulk landing whose packs' folder can't be synced after git add (here:
// it can't be opened) commits nothing: HEAD as it was, the pages written,
// not committed, the writer's drafts. Without that sync a host's crash
// could keep the commit and lose the pack's name.
func TestGitstoreBulkLandingSyncsThePacksFolderBeforeItCommits(t *testing.T) {
	t.Parallel()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n"})
	st.opts.Sync = true
	packDir := filepath.Join(st.root, ".git", "objects", "pack")
	head := st.opts.Git.RunGit("rev-parse", "HEAD").Stdout
	o := st.opts
	o.Git = gitLandAltered{st.opts.Git, func(args []string, r gitrepo.Result) gitrepo.Result {
		if slices.Contains(args, "diff") { // after git add, before the commit
			gitLandUnreadable(t, packDir, 0)
		}
		return r
	}}
	writes := bulkPackWrites(packMin)
	d, err := st.With(o).Land(context.Background(), storage.Landing{User: "alice", Writes: writes})
	if !errors.Is(err, storage.ErrNotCommitted) || !pagefiles.WrittenAnyway(err) || len(d.Written) != packMin || d.Version != "" {
		t.Errorf("version %q, %d written, %v: want written, not committed", d.Version, len(d.Written), err)
	}
	if now := st.opts.Git.RunGit("rev-parse", "HEAD").Stdout; now != head {
		t.Errorf("HEAD %s, was %s", now, head)
	}
	if gitstoreDraftWriter(drafts, st.root, writes[0].Rel) != "alice" {
		t.Errorf("drafts %v: want alice's", drafts.by)
	}
}

// A bulk landing whose pack is lost after git add (a host's crash that
// kept the index, which names its blobs, and lost the pack's name): the
// next landing of those pages commits nothing that names a missing blob.
// It fails, or it commits them whole.
func TestGitstoreBulkLandingNeverCommitsALostPacksBlobs(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n"})
	st.opts.Sync = true
	writes := bulkPackWrites(packMin)
	o := st.opts
	o.Git = gitLandAltered{st.opts.Git, func(args []string, r gitrepo.Result) gitrepo.Result {
		if slices.Contains(args, "diff") {
			_, packs := bulkPackObjects(t, st)
			for _, p := range packs {
				for _, ext := range []string{".pack", ".idx", ".rev"} {
					os.Remove(strings.TrimSuffix(p, ".pack") + ext)
				}
			}
			return gitrepo.Result{Code: 128, Stderr: "the host stopped"}
		}
		return r
	}}
	if _, err := st.With(o).Land(context.Background(), storage.Landing{User: "alice", Writes: writes}); err == nil {
		t.Fatal("the landing stopped after git add says nothing")
	}
	_, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: writes[:2]})
	// Every object the history names is there (rev-list doesn't read a
	// blob; cat-file looks for each).
	listed := st.opts.Git.RunGit("rev-list", "--objects", "--no-object-names", "--all")
	if r := st.opts.Git.RunGitEnv(time.Minute, listed.Stdout, nil, "cat-file", "--batch-check"); listed.Code != 0 || r.Code != 0 || strings.Contains(r.Stdout, " missing") {
		t.Errorf("a commit names a missing object (the landing said %v): %s%s", err, r.Stdout, r.Stderr)
	}
}
