package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// tagRenameSeenWiki: tagRenameStoresWiki with bob too, in no space but
// the main one, and in dev a closed tasks file that can't be read
// (dev/_tasks/closed.json), beside dev's task tagged old.
func tagRenameSeenWiki(t *testing.T) *Content {
	t.Helper()
	cn := tagRenameStoresWiki(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob")
	broken := filepath.Join(cn.Cfg.Data, "dev", "_tasks", "closed.json")
	if err := os.WriteFile(broken, []byte("{not json"), 0o666); err != nil {
		t.Fatal(err)
	}
	return cn
}

// tagRenameSeenFiles: the texts of the store key's page and task files,
// and its newest change, to compare before and after.
func tagRenameSeenFiles(t *testing.T, cn *Content, key, page string) string {
	t.Helper()
	dir := filepath.Join(cn.Cfg.Data, key)
	return plaintest.FileText(t, filepath.Join(dir, page+".md")) + "|" +
		plaintest.FileText(t, filepath.Join(dir, "_tasks", "tasks.json")) + "|" +
		plaintest.FileText(t, filepath.Join(dir, "_tasks", "closed.json")) + "|" +
		tagRenameStoresHead(t, cn, storage.StoreKey(key))
}

// A rename by who doesn't see dev (bob, in the main space alone; alice's
// connection given only the main space) reads nothing of dev: its broken
// tasks file refuses nothing and is never named, and dev, holding a task
// and a page with the tag, is left as it was; the main space is renamed.
func TestTagRenameSeenSkipsAnUnseenBrokenStore(t *testing.T) {
	for name, user := range map[string]access.Asker{
		"bob":            access.AsUser("bob"),
		"alice for main": access.AsUser("alice").WithSpaces([]string{"main"}),
	} {
		t.Run(name, func(t *testing.T) {
			cn := tagRenameSeenWiki(t)
			dev := tagRenameSeenFiles(t, cn, "dev", "b")
			if plan, err := cn.CheckTagRename(user, "old", "new", false); err != nil || plan.tasks != 1 {
				t.Fatalf("the check: %v, %+v", err, plan)
			}
			done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), user, "old", "new", false, "")
			if err != nil {
				t.Fatal(err)
			}
			if done.Tasks != 1 || len(done.Pages) != 1 || done.Pages[0] != "main/a" || done.Commits != 1 {
				t.Errorf("the rename says %+v", done)
			}
			if !tagRenameStoresRenamed(t, cn, "main", "a") {
				t.Error("main isn't renamed")
			}
			if got := tagRenameSeenFiles(t, cn, "dev", "b"); got != dev {
				t.Errorf("dev changed:\n%s\nwas\n%s", got, dev)
			}
		})
	}
}

// A broken tasks file in a store the asker sees (alice, in dev) refuses
// the whole rename: nothing written in any store, the main space's
// neither.
func TestTagRenameSeenRefusesABrokenSeenFile(t *testing.T) {
	cn := tagRenameSeenWiki(t)
	before := map[string]string{"main": tagRenameSeenFiles(t, cn, "main", "a"), "dev": tagRenameSeenFiles(t, cn, "dev", "b")}
	alice := access.AsUser("alice")
	if plan, err := cn.CheckTagRename(alice, "old", "new", false); err == nil {
		t.Errorf("the check plans %+v", plan)
	}
	if done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), alice, "old", "new", false, ""); err == nil {
		t.Errorf("the rename says %+v", done)
	}
	for key, page := range map[string]string{"main": "a", "dev": "b"} {
		if got := tagRenameSeenFiles(t, cn, key, page); got != before[key] {
			t.Errorf("%s changed:\n%s\nwas\n%s", key, got, before[key])
		}
	}
}

// A connection of alice's given only dev reads only dev: the broken file
// there refuses it (never named: it is dev's own), and the main space's
// task and page are never its business, unchanged.
func TestTagRenameSeenNarrowedToDev(t *testing.T) {
	cn := tagRenameSeenWiki(t)
	main := tagRenameSeenFiles(t, cn, "main", "a")
	user, ph := access.AsUser("alice").WithSpaces([]string{"dev"}), sharedtest.HoldPages(t, cn)
	_, err := cn.RenameTagOp(ph, user, "old", "new", false, "")
	if err == nil || strings.Contains(err.Error(), "main") {
		t.Errorf("the rename: %v", err)
	}
	if got := tagRenameSeenFiles(t, cn, "main", "a"); got != main {
		t.Errorf("main changed:\n%s\nwas\n%s", got, main)
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "dev", "_tasks", "closed.json")); err != nil {
		t.Fatal(err)
	}
	done, err := cn.RenameTagOp(ph, user, "old", "new", false, "")
	if err != nil || done.Tasks != 1 || len(done.Pages) != 1 || done.Pages[0] != "dev/b" {
		t.Fatalf("the rename once mended: %v, %+v", err, done)
	}
	if got := tagRenameSeenFiles(t, cn, "main", "a"); got != main {
		t.Errorf("main changed by dev's rename:\n%s\nwas\n%s", got, main)
	}
}

// A folder below a store's top that can't be listed (dev/sub) refuses the
// rename of who sees dev (alice), never read as no page there naming the
// tag: nothing written in any store. Who doesn't see dev (bob) never
// lists it: his rename goes on, dev left as it was.
func TestTagRenameSeenRefusesASeenFolderItCantList(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unlistable")
	cn := tagRenameStoresWiki(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob")
	sub := filepath.Join(cn.Cfg.Data, "dev", "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "c.md"), []byte("# C\n\n[[tasks: tag=old]]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sub, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sub, 0o755) })
	before := map[string]string{"main": tagRenameSeenFiles(t, cn, "main", "a"), "dev": tagRenameSeenFiles(t, cn, "dev", "b")}
	ph := sharedtest.HoldPages(t, cn)
	if done, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, ""); err == nil || !strings.Contains(err.Error(), "can't be listed") {
		t.Errorf("alice's rename: %v, %+v", err, done)
	}
	for key, page := range map[string]string{"main": "a", "dev": "b"} {
		if got := tagRenameSeenFiles(t, cn, key, page); got != before[key] {
			t.Errorf("%s changed:\n%s\nwas\n%s", key, got, before[key])
		}
	}
	if done, err := cn.RenameTagOp(ph, access.AsUser("bob"), "old", "new", false, ""); err != nil || len(done.Pages) != 1 {
		t.Errorf("bob's rename: %v, %+v", err, done)
	}
	if got := tagRenameSeenFiles(t, cn, "dev", "b"); got != before["dev"] {
		t.Errorf("dev changed by bob's rename:\n%s\nwas\n%s", got, before["dev"])
	}
}
