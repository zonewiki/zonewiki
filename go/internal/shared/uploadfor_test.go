package shared

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

const uploadForID = "0a1b2c3d-0000-4000-8000-0000000000c1"

// uploadForWiki: dev (alice, bob) and ops (alice, frank) each with a task of
// uploadForID; both keep scan.png, each its own, dev alone dev.png and ops
// ops.png.
func uploadForWiki(t *testing.T) *Shared {
	t.Helper()
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "dev", "title = Dev\nmembers = alice:writes, bob:writes\n")
	accesstest.WriteSpace(t, cn.Access, "ops", "title = Ops\nmembers = alice:writes, frank:writes\n")
	storetest.StartStores(t, cn.Store, cn.Settings())
	for _, space := range []string{"dev", "ops"} {
		uploadForTasks(t, cn, space, `[{"id":"`+uploadForID+`","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`)
		for _, name := range []string{"scan.png", space + ".png"} {
			accesstest.PutFile(t, cn.Access, layouttest.TaskUpload(layouttest.Space(space), uploadForID, name), []byte(space))
		}
	}
	return cn
}

// uploadForTasks: the space's open tasks are text.
func uploadForTasks(t *testing.T, cn *Shared, space, text string) {
	t.Helper()
	accesstest.PutFile(t, cn.Access, layouttest.TasksFile(layouttest.Space(space)), []byte(text))
	cn.TaskFiles.ForgetParsed()
}

// A task's file's address by the id alone, which every text has, shows the
// file of a task its reader sees, of two the first's that has it; one that
// names a space that space's alone, to who sees the task there. Any other is
// no file: a space the reader isn't in, none at all, a task that can't be
// read, never another's instead.
func TestAnAddressOfATasksFileIsTheReadersOwnTasks(t *testing.T) {
	cn := uploadForWiki(t)
	// opened: whose file (its text) who gets at the address; "" for none.
	opened := func(who, ref, name string) string {
		p, file, ok := cn.UploadFor(access.AsUser(who), "/uploads/_tasks/"+uploadForID+ref+"/"+name)
		if ok != (p != place.Place{}) || ok && !cn.Sees(p, access.AsUser(who)) {
			t.Errorf("%s, %s%s: %+v, %v", who, name, ref, p, ok)
		}
		if older, _, _ := cn.UploadFor(access.AsUser(who), "/_tasks/files/"+uploadForID+"/_assets/"+name); ref == "" && older != p {
			t.Errorf("%s, %s: the older address is %+v, not %+v", who, name, older, p)
		}
		if _, err := cn.StatUpload(p, file); err != nil {
			return ""
		}
		return place.OwnerFolder(p.Copy)
	}
	check := func(when string, want map[string][5]string) {
		t.Helper()
		for who, w := range want {
			got := [5]string{opened(who, "", "scan.png"), opened(who, "", "dev.png"), opened(who, "", "ops.png"), opened(who, "@dev", "scan.png"), opened(who, "@ops", "scan.png")}
			if got != w {
				t.Errorf("%s, %s: scan, dev, ops, scan@dev, scan@ops are %q, want %q", when, who, got, w)
			}
			for _, ref := range []string{"@nowhere", "@", "@Dev", "@~/alice/home", "@main"} {
				if got := opened(who, ref, "scan.png"); got != "" {
					t.Errorf("%s, %s: %s opens %s's", when, who, ref, got)
				}
			}
		}
	}
	check("both read", map[string][5]string{
		"alice": {"dev", "dev", "ops", "dev", "ops"}, "bob": {"dev", "dev", "", "dev", ""},
		"frank": {"ops", "", "ops", "", "ops"}, "dana": {}, store.Visitor: {}})
	uploadForTasks(t, cn, "dev", "{")
	check("dev's tasks unread", map[string][5]string{
		"alice": {"ops", "", "ops", "", "ops"}, "bob": {}, "frank": {"ops", "", "ops", "", "ops"}, "dana": {}})
}

// Of two tasks one reader sees, a file that can't be looked at in the first's
// folder is that task's and stays unread, never the other's of its name.
func TestAFileThatCantBeLookedAtIsNoOtherTasks(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("a folder that can't be looked into only a disk has")
	}
	cn := uploadForWiki(t)
	folder, _ := cn.KeptFolder(place.PlaceOfTask(uploadForID, taskmodel.SpaceOwner("dev")))
	accesstest.LockFolder(t, cn.Access, folder, 0)
	p, _, ok := cn.UploadFor(access.AsUser("alice"), "/uploads/_tasks/"+uploadForID+"/scan.png")
	if !ok || p.Copy != taskmodel.SpaceOwner("dev") {
		t.Errorf("alice's scan.png is %+v's (%v), want dev's", p.Copy, ok)
	}
}

// An upload goes to the task it names, or by the id alone to the one its
// sender sees; where that doesn't tell which, or can't be told, it is refused
// with the names of those they see, never put with the first. A claimed id
// is its uploader's own space's alone.
func TestAnUploadGoesToTheTaskItNamesOrNone(t *testing.T) {
	cn := uploadForWiki(t)
	const claimed, free = "0a1b2c3d-0000-4000-8000-0000000000c2", "0a1b2c3d-0000-4000-8000-0000000000c3"
	if !cn.ClaimUnsaved(access.AsUser("alice"), claimed) {
		t.Fatal("no claim")
	}
	// check: where each upload goes, by the space's folder, or the start of
	// what refuses it.
	check := func(when string, want map[[2]string]string) {
		t.Helper()
		for c, want := range want {
			ref, isNew := strings.CutPrefix(c[1], "new ")
			p, err := cn.TaskUploadPlace(access.AsUser(c[0]), ref, isNew)
			got := place.OwnerFolder(p.Copy)
			if pe, ok := refusal.RefusalOf(err); ok {
				got = pe.Text()
				if (pe.Kind == refusal.RefusedNotFound) != (got == "No such task") || p != (place.Place{}) {
					t.Errorf("%s, %v: %v, %+v", when, c, pe.Kind, p)
				}
			}
			if got != want {
				t.Errorf("%s, %v: %q, want %q", when, c, got, want)
			}
		}
	}
	which := func(names string) string {
		return "There is, or may be, more than one task of this id, each in a space of its own, so nothing was uploaded. Name the one the file is for: " + names + "."
	}
	const none = "No such task"
	const unread = "Some of your tasks can't be read now, so whether one has this id can't be told: nothing was uploaded. Try again later."
	dev, ops := uploadForID+"@dev", uploadForID+"@ops"
	check("both read", map[[2]string]string{
		{"alice", dev}: "dev", {"alice", ops}: "ops", {"alice", uploadForID}: which(dev + ", " + ops), {"alice", "new " + uploadForID}: which(dev + ", " + ops),
		{"bob", uploadForID}: "dev", {"bob", dev}: "dev", {"bob", ops}: none, {"frank", uploadForID}: "ops", {"frank", dev}: none,
		{"dana", uploadForID}: none, {"dana", dev}: none, {store.Visitor, dev}: none, {store.Visitor, "new " + free}: none,
		{"alice", uploadForID + "@"}: none, {"alice", uploadForID + "@Dev"}: none, {"alice", uploadForID + "@nowhere"}: none, {"alice", uploadForID + "@main"}: none,
		{"alice", "new " + dev}: none, {"alice", "../lists"}: none, {"alice", "new ../lists"}: none, {"alice", "../lists@dev"}: none,
		{"alice", claimed}: "~/alice/home", {"alice", claimed + "@dev"}: none, {"alice", claimed + "@main"}: none, {"bob", claimed}: none,
		{"alice", free}: none,
	})
	uploadForTasks(t, cn, "dev", "{")
	check("dev's tasks unread", map[[2]string]string{
		{"alice", uploadForID}: which(ops), {"alice", ops}: "ops", {"alice", dev}: none, {"bob", uploadForID}: unread, {"bob", "new " + free}: unread,
		{"frank", uploadForID}: "ops", {"frank", free}: none, {"frank", "new " + free}: none, {"alice", claimed}: unread,
	})
}

// A ticket names the task of the place chosen for its file, also when that
// task has moved since: spent, it is refused, never sent after the task to its
// new space. An id whose files wait stays as it is, whatever space its task is
// then made in, also where its claim is an earlier run's; one a task has is no
// waiting one, though its claim is held.
func TestATicketNamesTheTaskOfThePlaceChosen(t *testing.T) {
	cn := uploadForWiki(t)
	const claimed, moved, earlier = "0a1b2c3d-0000-4000-8000-0000000000c2", "0a1b2c3d-0000-4000-8000-0000000000c3", "0a1b2c3d-0000-4000-8000-0000000000c4"
	alice := access.AsUser("alice")
	accesstest.PutFile(t, cn.Access, ".zone/unsaved-files.json", []byte(`{"`+earlier+`":{"by":"alice","at":"`+cn.Now().Format("2006-01-02T15:04")+`"}}`))
	if !cn.ClaimUnsaved(alice, claimed) || !cn.ClaimUnsaved(alice, moved) || cn.OwnUnsaved(alice, earlier) {
		t.Fatal("the claims aren't as they should be")
	}
	dev, ops, own := layouttest.Space("dev"), layouttest.Space("ops"), layouttest.Own("alice")
	// movedAt: the task moved is in the folder alone, by hand: its claim stays.
	movedAt := func(at string) {
		for _, folder := range []string{dev, ops, own} {
			text := "[]"
			if folder == at {
				text = `[{"id":"` + moved + `","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`
			}
			accesstest.PutFile(t, cn.Access, layouttest.TasksFile(folder), []byte(text))
		}
		cn.TaskFiles.ForgetParsed()
	}
	for _, c := range []struct{ at, ref, want, spent string }{
		{dev, moved, moved + "@dev", "No such task"},
		{dev, moved + "@dev", moved + "@dev", "No such task"},
		{own, moved, moved + "@~/alice/home", "No such task"},
		{dev, claimed, claimed, ""},
		{dev, earlier, earlier, ""},
	} {
		movedAt(c.at)
		p, name, err := cn.TaskUploadNamed(alice, c.ref, false)
		if err != nil {
			t.Fatalf("%s: %v", c.ref, err)
		}
		if name != c.want {
			t.Errorf("%s in %s: the ticket names %s, want %s", c.ref, c.at, name, c.want)
		}
		movedAt(ops)
		spent, err := cn.TaskUploadPlace(alice, name, false)
		said := ""
		if pe, ok := refusal.RefusalOf(err); ok {
			said = pe.Text()
		}
		if said != c.spent || c.spent == "" && spent != p {
			t.Errorf("%s in %s, spent as %s: %+v, %q, want %q", c.ref, c.at, name, spent, said, c.spent)
		}
	}
}
