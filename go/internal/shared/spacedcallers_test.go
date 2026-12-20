package shared

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// R7f: the uploads and task files' folders as the wiki's layout keeps
// them, the OneStore answers unchanged beside them.

// spacedCallersShared: a test wiki on SpaceStores (main, dev), with files
// written at their rels below Data.
func spacedCallersShared(t *testing.T, files ...string) *Shared {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store")
	}
	sh := testShared(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	sh.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	for _, f := range files {
		abs := filepath.Join(sh.Cfg.Data, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte("bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return sh
}

func TestSpacedCallersUploadOf(t *testing.T) {
	one := testShared(t, nil)
	if p, name, ok := one.UploadOf("_assets/a.png"); !ok || name != "a.png" || p != place.Everyone() {
		t.Errorf("OneStore: UploadOf(_assets/a.png) = %v, %q, %v", p, name, ok)
	}
	sh := spacedCallersShared(t)
	if p, name, ok := sh.UploadOf("main/_assets/a.png"); !ok || name != "a.png" || p != place.Everyone() {
		t.Errorf("SpaceStores: UploadOf(main/_assets/a.png) = %v, %q, %v", p, name, ok)
	}
	for _, rel := range []string{"_assets/a.png", "Main/_assets/a.png", "main/x/../_assets/a.png", "ſpaces/_assets/a.png"} {
		if p, _, ok := sh.UploadOf(rel); ok {
			t.Errorf("SpaceStores: UploadOf(%q) is %v's", rel, p)
		}
	}
}

func TestSpacedCallersCarryTaskFiles(t *testing.T) {
	sh := spacedCallersShared(t, "main/_tasks/files/t1/_assets/a.png")
	writes, err := sh.carryTaskFiles([]taskfiles.Moved{{ID: "t1", From: taskmodel.SharedOwner(), To: taskmodel.SpaceOwner("dev")}})
	if err != nil || len(writes) != 1 || writes[0].Rel != "dev/_tasks/files/t1/_assets/a.png" || writes[0].From != "main/_tasks/files/t1/_assets/a.png" {
		t.Errorf("main's t1 to dev: %+v, %v; want its upload moved to dev's folder", writes, err)
	}
}

func TestSpacedCallersPrivateSpacesTop(t *testing.T) {
	for _, c := range []struct {
		l    place.StoreLayout
		user string
		want string
		ok   bool
	}{
		{place.OneStore, "alice", "spaces/~/alice", true},
		{place.SpaceStores, "alice", "~/alice", true},
		{place.SpaceStores, "", "", false},
		{place.SpaceStores, "Alice/..", "", false},
	} {
		got, ok := privateSpacesTop(c.l, c.user)
		if ok != c.ok || ok && got != c.want {
			t.Errorf("privateSpacesTop(%v, %q) = %q, %v; want %q, %v", c.l, c.user, got, ok, c.want, c.ok)
		}
	}
}
