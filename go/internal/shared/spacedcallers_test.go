package shared

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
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

// One store (rule 6: left red since testShared keeps a store per space).
func TestSpacedCallersUploadOfOneStore(t *testing.T) {
	one := testShared(t, nil)
	if p, name, ok := one.UploadOf("_assets/a.png"); !ok || name != "a.png" || p != place.Everyone() {
		t.Errorf("OneStore: UploadOf(_assets/a.png) = %v, %q, %v", p, name, ok)
	}
}

func TestSpacedCallersUploadOf(t *testing.T) {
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
	writes, expect, err := sh.carryTaskFiles([]taskfiles.Moved{{ID: "t1", From: taskmodel.SharedOwner(), To: taskmodel.SpaceOwner("dev")}})
	from := "main/_tasks/files/t1/_assets/a.png"
	if err != nil || len(writes) != 2 || writes[0].Rel != "dev/_tasks/files/t1/_assets/a.png" || writes[0].Body == nil || writes[0].Size != 5 ||
		writes[1].Rel != from || !writes[1].Removes() || writes[0].MayFail || writes[1].MayFail ||
		len(expect) != 2 || expect[0].Rel != writes[0].Rel || !expect[0].At.IsZero() || expect[1].Rel != from || expect[1].At.IsZero() {
		t.Errorf("main's t1 to dev: %+v, %+v, %v; want its upload copied into dev's folder where none is, the old one removed as listed, neither MayFail", writes, expect, err)
	}
}

// A removed private space's task folder is found under SpaceStores too,
// in its store below ~/alice (a page in it too: the router lists a store
// below ~/alice by what its top holds): its owner is a closed one, the
// space still in the settings (home) and a folder of no task files are not.
func TestSpacedCallersClosedPrivateOwners(t *testing.T) {
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store")
	}
	sh := testShared(t, map[string]string{"main/a": "# A\n"})
	withUsers(t, sh, "alice")
	for _, f := range []string{"~/alice/home/_tasks/tasks.json", "~/alice/old/_tasks/tasks.json", "~/alice/old/a.md", "~/alice/bare/a.md"} {
		abs := filepath.Join(sh.Cfg.Data, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte("[]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sh.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "~/alice/home", "~/alice/old", "~/alice/bare"})
	every := sh.TaskFiles.EveryOwner()
	got := sh.closedPrivateOwners(every)
	if want := []taskmodel.Owner{taskmodel.PrivateSpaceOwner("alice", "old")}; !slices.Equal(got, want) {
		t.Errorf("closed owners %v (every %v); want %v", got, every, want)
	}
}

// An upload is kept for a page in its place's folder under SpaceStores:
// main's, a group's the user is in, their own private space's; never a
// page another sees alone, of no one's (the top, another case).
func TestSpacedCallersUploadPlaceAndPath(t *testing.T) {
	sh := spacedCallersShared(t)
	withGroups(t, sh, nil, "alice:dev", "bob")
	dev, alice := place.Place{Kind: place.OfSpace, Name: "dev"}, place.Place{Kind: place.OfUser, Name: "alice"}
	for _, c := range []struct {
		user, page string
		want       place.Place
		ok         bool
	}{
		{"alice", "main/a", place.Everyone(), true},
		{"alice", "dev/b", dev, true},
		{"alice", "~/alice/home/x", alice, true},
		{"bob", "dev/b", place.Place{}, false},
		{"bob", "~/alice/home/x", place.Place{}, false},
		{"alice", "a", place.Place{}, false},
		{"alice", "MAIN/a", place.Place{}, false},
		{"alice", "Dev/b", place.Place{}, false},
	} {
		if p, ok := sh.UploadPlace(access.AsUser(c.user), c.page); ok != c.ok || p != c.want {
			t.Errorf("UploadPlace(%s, %q) = %+v, %v; want %+v, %v", c.user, c.page, p, ok, c.want, c.ok)
		}
	}
	for _, c := range []struct {
		p          place.Place
		name, want string
	}{
		{place.Everyone(), "a.png", "main/_assets/a.png"},
		{dev, "a.png", "dev/_assets/a.png"},
		{alice, "a.png", "~/alice/home/_assets/a.png"},
		{dev, "../a.png", ""},
		{place.Place{}, "a.png", ""},
	} {
		if rel, ok := sh.UploadPath(c.p, c.name); ok != (c.want != "") || rel != c.want {
			t.Errorf("UploadPath(%+v, %q) = %q, %v; want %q", c.p, c.name, rel, ok, c.want)
		}
	}
}
