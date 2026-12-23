// What each kind of place answers: whose it is, its folder as kept and as
// an address names it, its home, its uploads, its tasks' owner, and the
// folders a name or an address stands for.

package place_test

import (
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// Every kind of place, one of each, and what it answers: a place nobody
// named answers nothing, so what forgets to say whose something is shows
// it to nobody.
func TestEachKindOfPlaceAnswersItsOwn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name                               string
		p                                  place.Place
		shared, guide, personal, members   bool
		user, group, folder, address, home string
		uploads                            string
		uploadsOK                          bool
		index, limit                       string
		owner                              taskmodel.Owner
		ownerOK                            bool
	}{
		{"no one's", place.Place{}, false, false, false, false, "", "", "", "", "", "", false, "", "", taskmodel.Owner{}, false},
		{"everyone's", place.Everyone(), true, false, false, false, "", "", "main", "", "main/index", "main/_assets", true, "", "main", taskmodel.SharedOwner(), true},
		{"alice's", place.Place{Kind: place.OfUser, Name: "alice"}, false, false, true, false, "alice", "", "~/alice/home", "spaces/~alice",
			"~/alice/home/index", "~/alice/home/_assets", true, "", "", taskmodel.UserOwner("alice"), true},
		{"alice's journal", place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}, false, false, true, false, "alice", "",
			"~/alice/journal", "spaces/~alice/journal", "~/alice/journal/index", "~/alice/journal/_assets", true, "", "",
			taskmodel.PrivateSpaceOwner("alice", "journal"), true},
		{"dev's", place.Place{Kind: place.OfSpace, Name: "dev"}, false, false, false, true, "", "dev", "dev", "spaces/dev",
			"dev/index", "dev/_assets", true, "dev", "dev", taskmodel.SpaceOwner("dev"), true},
		{"a task's", place.PlaceOfTask("t1"), false, false, false, false, "", "", "", "_tasks/files/t1", "",
			"", false, "", "", taskmodel.Owner{}, false},
		{"the guide", place.Place{Kind: place.OfGuide}, false, true, false, false, "", "", "main", "", "", "", false, "", "main", taskmodel.Owner{}, false},
	} {
		p := c.p
		if p.Shared() != c.shared || p.WikiGuide() != c.guide || p.Personal() != c.personal || p.ForMembers() != c.members {
			t.Errorf("%s: shared %v guide %v personal %v for members %v", c.name, p.Shared(), p.WikiGuide(), p.Personal(), p.ForMembers())
		}
		if p.User() != c.user || p.Author() != c.user || p.Group() != c.group {
			t.Errorf("%s: user %q author %q group %q", c.name, p.User(), p.Author(), p.Group())
		}
		// No one's has no folder and no address (ok false), a task's an
		// address alone, every other kind both.
		folder, folderOK := place.SpaceStores.Folder(p)
		address, addressOK := p.AddressFolder()
		kept := p != place.Place{}
		if folder != c.folder || folderOK != (kept && p.Kind != place.OfTask) || address != c.address || addressOK != kept || place.SpaceStores.Home(p) != c.home {
			t.Errorf("%s: folder %q %v address %q %v home %q", c.name, folder, folderOK, address, addressOK, place.SpaceStores.Home(p))
		}
		if up, ok := place.SpaceStores.Uploads(p); up != c.uploads || ok != c.uploadsOK {
			t.Errorf("%s: uploads %q %v", c.name, up, ok)
		}
		if p.IndexName() != c.index || p.LimitName() != c.limit {
			t.Errorf("%s: index %q limit %q", c.name, p.IndexName(), p.LimitName())
		}
		// A place that keeps no tasks has no owner (the zero Owner, never the
		// shared one); its lists' plain names are the main space's.
		lists := c.owner
		if !c.ownerOK {
			lists = taskmodel.SharedOwner()
		}
		if o, ok := p.TasksOwner(); o != c.owner || ok != c.ownerOK || p.ListsOwner() != lists {
			t.Errorf("%s: tasks' owner %q %v, lists' %q", c.name, o, ok, p.ListsOwner())
		}
	}
	// A group's own index is kept by a name a group may have, none else.
	if got := (place.Place{Kind: place.OfSpace, Name: "Bad_Name"}).IndexName(); got != "" {
		t.Errorf("an index named %q", got)
	}
}

// A task's files are a place of their own, named by the task.
func TestPlaceOfTask(t *testing.T) {
	t.Parallel()
	if got := place.PlaceOfTask("t1"); got.Kind != place.OfTask || got.Name != "t1" || got == place.PlaceOfTask("t2") {
		t.Errorf("PlaceOfTask: %+v", got)
	}
	for owner, want := range map[string]string{"": "main/_tasks/files/t1", "alice": "~/alice/home/_tasks/files/t1",
		"@dev": "dev/_tasks/files/t1", "alice/journal": "~/alice/journal/_tasks/files/t1"} {
		if got, ok := place.SpaceStores.TaskFilesFolder(taskmodel.ParseOwner(owner), "t1"); got != want || !ok {
			t.Errorf("TaskFilesFolder(%q): %q, want %q", owner, got, want)
		}
	}
	for _, id := range []string{"../../x", "a/b", "", ".", ".."} {
		if got, ok := place.SpaceStores.TaskFilesFolder(taskmodel.SharedOwner(), id); ok || got != "" {
			t.Errorf("TaskFilesFolder(%q): %q, %v, want refused", id, got, ok)
		}
	}
}

// kindsFolder: a folder whose ok is true, "!" where not.
func kindsFolder(folder string, ok bool) string {
	if !ok {
		return "!"
	}
	return folder
}

// A place's folder by its name, and by the name an address gives it: "~"
// and a user's name is their personal space's, any other name a made
// space's.
func TestTheFoldersOfNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ got, want string }{
		{place.SpaceStores.UserFolder("alice"), "~/alice/home"},
		{place.SpaceStores.SpaceFolder("dev"), "dev"},
		{kindsFolder(place.SpaceStores.PrivateSpaceFolder("alice", "journal")), "~/alice/journal"},
		{kindsFolder(place.SpaceStores.AddressedFolder("~alice")), "~/alice/home"},
		{kindsFolder(place.SpaceStores.AddressedFolder("~alice/journal")), "~/alice/journal"},
		{kindsFolder(place.SpaceStores.AddressedFolder("dev")), "dev"},
		{kindsFolder(place.SpaceStores.AddressedFolder("~")), "!"},
		{place.SpacesFolder(), "spaces"},
		{place.FormerUsersFolder(), "private"},
		{place.FormerGroupsFolder(), "groups"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
	// An address's folder and back: a user's and a private space's.
	for _, p := range []place.Place{{Kind: place.OfUser, Name: "alice"}, {Kind: place.OfUser, Name: "alice", Space: "journal"}, {Kind: place.OfSpace, Name: "dev"}} {
		addr, _ := p.AddressFolder()
		folder, _ := place.SpaceStores.Folder(p)
		if got, _ := place.SpaceStores.AddressedFolder(addr[len("spaces/"):]); got != folder {
			t.Errorf("%+v: address %q is the folder %q, want %q", p, addr, got, folder)
		}
	}
}

// What a folder lists, and what moves between places without changing who
// sees it: a place's own folder lists it alone, a user's personal
// folder their private spaces' not.
func TestListsAndSamePeople(t *testing.T) {
	t.Parallel()
	alice := place.Place{Kind: place.OfUser, Name: "alice"}
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	bob := place.Place{Kind: place.OfUser, Name: "bob"}
	dev := place.Place{Kind: place.OfSpace, Name: "dev"}
	ops := place.Place{Kind: place.OfSpace, Name: "ops"}
	for _, c := range []struct {
		name        string
		p, q        place.Place
		lists, same bool
	}{
		{"alice's own", alice, alice, true, true},
		{"her journal in her folder", alice, journal, false, true},
		{"her folder in her journal", journal, alice, false, true},
		{"bob's in hers", alice, bob, false, false},
		{"dev in itself", dev, dev, true, true},
		{"ops in dev", dev, ops, false, false},
		{"dev at the top", place.Everyone(), dev, false, false},
		{"the guide in the main space", place.Everyone(), place.Place{Kind: place.OfGuide}, true, false},
		{"alice's in dev", dev, alice, false, false},
		// No one's lists nothing and is listed nowhere, the main space's
		// top neither.
		{"no one's at the top", place.Everyone(), place.Place{}, false, false},
		{"the top in no one's", place.Place{}, place.Everyone(), false, false},
		{"no one's in no one's", place.Place{}, place.Place{}, false, true},
		{"no one's in the guide", place.Place{Kind: place.OfGuide}, place.Place{}, false, false},
		{"no one's in alice's", alice, place.Place{}, false, false},
	} {
		if got := place.SpaceStores.Lists(c.p, c.q); got != c.lists {
			t.Errorf("%s: lists %v", c.name, got)
		}
		if got := c.p.SamePeople(c.q); got != c.same {
			t.Errorf("%s: same people %v", c.name, got)
		}
	}
}

// ASCIILower folds A-Z alone.
func TestASCIILower(t *testing.T) {
	t.Parallel()
	if got := place.ASCIILower("ÄBc-Ω"); got != "Äbc-Ω" {
		t.Errorf("ASCIILower: %q", got)
	}
}

// What a made space and a private space may be called: a group's name,
// none of the words that name a place or an entry, and a private space
// not index; a new one not home either.
func TestSpaceNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"dev", "a", "team-2", "index"} {
		if !place.SpaceName(name) {
			t.Errorf("%q refused as a space's name", name)
		}
	}
	for _, name := range []string{"private", "main", "everyone", "admins", "shared", "Dev", "", "-x", "_tasks", "a/b", "~alice"} {
		if place.SpaceName(name) {
			t.Errorf("%q taken as a space's name", name)
		}
	}
	for _, c := range []struct {
		name              string
		private, makeable bool
	}{
		{"journal", true, true},
		{"home", true, false},
		{"index", false, false},
		{"main", false, false},
		{"Home", false, false},
		{"", false, false},
	} {
		if place.PrivateSpaceName(c.name) != c.private || place.MakeablePrivateSpaceName(c.name) != c.makeable {
			t.Errorf("%q: PrivateSpaceName %v, MakeablePrivateSpaceName %v; want %v, %v", c.name,
				place.PrivateSpaceName(c.name), place.MakeablePrivateSpaceName(c.name), c.private, c.makeable)
		}
	}
}

// An upload's path taken apart, in the _assets/ form and under
// UploadsPrefix: the space's folder as an address names it and what
// follows its name there (the query and fragment kept); a task's file and
// anything else is no upload's in a space.
func TestUploadPath(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		target, folder, rest string
		addr                 bool
	}{
		{"/_assets/a.png", "", "a.png", false},
		{"/spaces/dev/_assets/f.pdf", "spaces/dev", "f.pdf", false},
		{"/spaces/~alice/_assets/x", "spaces/~alice", "x", false},
		{"/spaces/~alice/journal/_assets/x/y", "spaces/~alice/journal", "x/y", false},
		{"/uploads/main/a.png", "", "a.png", true},
		{"/uploads/dev/f.pdf?x=1#p", "spaces/dev", "f.pdf?x=1#p", true},
		{"/uploads/~alice/x", "spaces/~alice", "x", true},
		{"/uploads/~alice/journal/x#a/b", "spaces/~alice/journal", "x#a/b", true},
	} {
		if folder, rest, addr, ok := place.UploadPath(c.target); !ok || folder != c.folder || rest != c.rest || addr != c.addr {
			t.Errorf("UploadPath(%q): %q %q %v %v", c.target, folder, rest, addr, ok)
		}
	}
	for _, target := range []string{"_assets/a.png", "/notes/_assets/x", "/spaces/Dev/_assets/x", "/spaces/~/alice/_assets/x", "/assets/x",
		"/uploads/_tasks/t1/x", "/uploads/dev", "/uploads/dev/../x", "/_tasks/files/t1/_assets/x", "uploads/dev/x"} {
		if folder, rest, addr, ok := place.UploadPath(target); ok {
			t.Errorf("UploadPath(%q): %q %q %v", target, folder, rest, addr)
		}
	}
	for folder, want := range map[string]string{"": "", "spaces/dev": "dev", "spaces/~alice/journal": "~alice/journal", "notes": "", "spaces": ""} {
		if got := place.UploadSpaceName(folder); got != want {
			t.Errorf("UploadSpaceName(%q) = %q, want %q", folder, got, want)
		}
	}
}

// A link's new page goes into the folder of a user's place or a group's
// (a private space's too), and of no other place.
func TestLinkedFolderIsAUsersOrAGroups(t *testing.T) {
	t.Parallel()
	for p, want := range map[place.Place]string{
		{Kind: place.OfUser, Name: "alice"}:                   "~/alice/home",
		{Kind: place.OfUser, Name: "alice", Space: "journal"}: "~/alice/journal",
		{Kind: place.OfSpace, Name: "dev"}:                    "dev",
		place.Everyone():                                      "",
		{Kind: place.OfGuide}:                                 "",
		place.PlaceOfTask("t1"):                               "",
	} {
		if got := place.SpaceStores.LinkedFolder(p); got != want {
			t.Errorf("%+v: %q, want %q", p, got, want)
		}
	}
}

// The main space's folder is MainFolder, the wiki's guide's too (kept
// there), whatever MainFolder is; no one's has none, so its "" is never
// read as the main space's.
func TestMainFolderIsTheMainSpacesAndTheGuides(t *testing.T) {
	t.Parallel()
	for _, p := range []place.Place{place.Everyone(), {Kind: place.OfGuide}} {
		if f, ok := place.SpaceStores.Folder(p); f != place.SpaceStores.MainFolder() || !ok {
			t.Errorf("%+v: folder %q %v, want the main space's %q", p, f, ok, place.SpaceStores.MainFolder())
		}
	}
	if f, ok := place.SpaceStores.Folder(place.Place{}); ok || f != "" {
		t.Errorf("no one's: folder %q %v, want none", f, ok)
	}
	if got := place.SpaceStores.OwnerFolder(taskmodel.SharedOwner()); got != place.SpaceStores.MainFolder() {
		t.Errorf("the shared owner's folder %q, want the main space's", got)
	}
}
