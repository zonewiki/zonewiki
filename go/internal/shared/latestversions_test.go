package shared

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// latestVersionsOf: the ids of the versions LatestVersions gives for n,
// failing the test on an error.
func latestVersionsOf(t *testing.T, cn *Shared, n int) []string {
	t.Helper()
	vs, err := cn.LatestVersions(t.Context(), "main", n)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, v := range vs {
		ids = append(ids, string(v.ID))
	}
	return ids
}

// LatestVersions gives the n newest versions, newest first, each with
// the files it changed; none for n below 1, all there are for more.
func TestLatestVersionsNewestFirst(t *testing.T) {
	cn := importOpContent(t)
	var shas []string
	for _, rel := range []string{"main/a.md", "main/b.md", "main/c.md"} {
		id := accesstest.Land(t, cn.Access, "alice", "Save "+rel, map[string]*string{rel: plaintest.TextPtr("# P\n")})
		shas = append([]string{id}, shas...)
	}
	if got := latestVersionsOf(t, cn, 2); !slices.Equal(got, shas[:2]) {
		t.Errorf("2: %v, want %v", got, shas[:2])
	}
	if got := latestVersionsOf(t, cn, 0); got != nil {
		t.Errorf("0: %v", got)
	}
	if got := latestVersionsOf(t, cn, 100); len(got) < 3 || !slices.Equal(got[:3], shas) {
		t.Errorf("100: %v", got)
	}
	vs, err := cn.LatestVersions(t.Context(), "main", 1)
	if err != nil || len(vs) != 1 || len(vs[0].Files) != 1 || vs[0].Files[0] != (storage.FileChange{Rel: "main/c.md", How: storage.Added}) {
		t.Errorf("the newest's files: %+v %v", vs, err)
	}
}

// Where the history can't be read (the wiki's .git gone under a running
// wiki, or every git failing), LatestVersions is an error, never "no
// versions".
func TestLatestVersionsFailIsAnError(t *testing.T) {
	storetest.OnDiskOnly(t, "git log failing, .git taken away")
	cn := importOpContent(t)
	t.Run("git fails", func(t *testing.T) {
		plaintest.FailingGit(t, "log")
		if vs, err := cn.LatestVersions(t.Context(), "main", 5); err == nil {
			t.Errorf("no error: %+v", vs)
		}
	})
	if err := os.Rename(filepath.Join(cn.Cfg.Data, "main", ".git"), filepath.Join(cn.Cfg.Data, "main", ".git-away")); err != nil {
		t.Fatal(err)
	}
	if vs, err := cn.LatestVersions(t.Context(), "main", 5); err == nil {
		t.Errorf(".git gone: no error: %+v", vs)
	}
}

// RecentCommits reads each store named once, and one none of the wiki's
// adds nothing and takes nothing of another's out: the window of the
// wiki kept whole, as asked of its own store alone.
func TestLatestVersionsRecentOfEachStoreNamed(t *testing.T) {
	cn := importOpContent(t)
	id := accesstest.Land(t, cn.Access, "alice", "Save a", map[string]*string{"main/a.md": plaintest.TextPtr("# A\n")})
	own := cn.RecentCommits([]storage.StoreKey{"main"})
	v := storage.VersionAt{Store: "main", ID: storage.Version(id)}
	if !own.Has(v) || !slices.Equal(own.Files["main/a.md"], []storage.VersionAt{v}) {
		t.Fatalf("RecentCommits of the wiki's store: %+v; want %v with main/a.md", own, v)
	}
	if got := cn.RecentCommits([]storage.StoreKey{"main", "ops", "main"}); len(got.Tasks) != len(own.Tasks) || !slices.Equal(got.Files["main/a.md"], own.Files["main/a.md"]) {
		t.Errorf("RecentCommits of it twice and ops: %+v; want %+v", got, own)
	}
	if got := cn.RecentCommits(nil); len(got.Tasks) != 0 {
		t.Errorf("RecentCommits of no store: %+v", got)
	}
	if vs, err := cn.LatestVersions(t.Context(), "ops", 5); err == nil {
		t.Errorf("LatestVersions of a store none of the wiki's: no error: %+v", vs)
	}
}
