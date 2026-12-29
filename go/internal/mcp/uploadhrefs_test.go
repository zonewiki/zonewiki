package mcp

import (
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki/wikitest"
)

// uploadHrefsWiki: alice in dev with her private space journal, bob in
// no space.
func uploadHrefsWiki(t *testing.T) *Tools {
	t.Helper()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", ""); err != nil {
			t.Fatal(err)
		}
	})
	return toolsFor(wk)
}

// upload_file's markdown links the file from the page it is for, relative
// to the page's file where the file is kept with the page (a main page, a
// group's, a private space's); a task's or none's by its address.
func TestUploadFileLinksRelativeFromItsPage(t *testing.T) {
	t.Parallel()
	tl := uploadHrefsWiki(t)
	alice := access.AsUser("alice")
	for _, c := range []struct{ page, file, want string }{
		{"main/notes/plan", "a.txt", "[a.txt](../_assets/a.txt)"},
		{"main/plans", "My Deck.txt", "[My Deck.txt](_assets/My%20Deck.txt)"},
		{"dev/recipes/soup", "d.txt", "[d.txt](../_assets/d.txt)"},
		{"~/alice/home/notes/x", "o.txt", "[o.txt](../_assets/o.txt)"},
		{"~/alice/journal/day", "p.png", "![p.png](_assets/p.png)"},
		{"main/plans", "Report.html", "![Report.html](_assets/Report.html)"},
		{"", "n.txt", "[n.txt](/_assets/n.txt)"},
	} {
		got, err := writeHeld(tl, (*Tools).uploadFileTool, storeReadsArgs("filename", c.file, "text", "x", "page", c.page), "", alice)
		if err != nil || !strings.HasSuffix(got, "\n"+c.want) {
			t.Errorf("upload_file %s for %q: %q, %v; want the markdown %s", c.file, c.page, got, err, c.want)
		}
	}
}

// read_file takes a link relative to its page with that page: only a file
// of the page's own place's uploads, and only for who sees that place
// through their connection; a link reaching past the page's space, or into
// a private space from its user's personal space, is no file.
func TestReadFileReadsALinkRelativeToItsPage(t *testing.T) {
	t.Parallel()
	tl := uploadHrefsWiki(t)
	alice := access.AsUser("alice")
	for page, file := range map[string]string{"main/plans": "m.txt", "dev/x": "d.txt", "~/alice/home/x": "o.txt", "~/alice/journal/x": "j.txt"} {
		if _, err := writeHeld(tl, (*Tools).uploadFileTool, storeReadsArgs("filename", file, "text", "text of "+file, "page", page), "", alice); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		who            asker.Asker
		page, url, got string
	}{
		{alice, "main/recipes/soup", "../_assets/m.txt", "text of m.txt"},
		{alice, "main/plans.md", "_assets/m.txt?v=1", "text of m.txt"},
		{alice, "dev/a/b/c", "../../_assets/d.txt", "text of d.txt"},
		{alice, "~/alice/home/notes/x", "../_assets/o.txt", "text of o.txt"},
		{alice, "~/alice/journal/x", "_assets/j.txt", "text of j.txt"},
		{alice, "dev/x", "/spaces/dev/_assets/d.txt", "text of d.txt"}, // an address, page or not
		{alice, "dev/x", "/uploads/dev/d.txt", "text of d.txt"},
		{access.AsUser("bob"), "main/plans", "_assets/m.txt", "text of m.txt"},
		{access.AsUser("bob"), "main/wiki-guide", "_assets/m.txt", "text of m.txt"}, // the guide's are the main space's
		// No file: past the page's space, another's place, or not the connection's.
		{alice, "main/plans", "../dev/_assets/d.txt", ""},
		{alice, "main/a/b", "../../dev/_assets/d.txt", ""},
		{alice, "dev/x", "../main/_assets/m.txt", ""},
		{alice, "~/alice/home/x", "journal/_assets/j.txt", ""},
		{alice, "~/alice/home/notes/x", "../journal/_assets/j.txt", ""},
		{alice, "~/alice/journal/x", "../_assets/o.txt", ""},
		{alice, "dev/x", "_assets/%2E%2E/d.txt", ""},
		{access.AsUser("bob"), "dev/x", "_assets/d.txt", ""},
		{access.AsUser("bob"), "~/alice/home/x", "_assets/o.txt", ""},
		{asker.Asker{Name: "alice", OnlySpaces: true}, "dev/x", "_assets/d.txt", ""},
		{asker.Asker{Name: "alice", NoPrivate: true}, "~/alice/journal/x", "_assets/j.txt", ""},
		{alice, "", "_assets/m.txt", ""},
	} {
		got, err := tl.readFileTool(storeReadsArgs("url", c.url, "page", c.page), "", c.who)
		switch {
		case c.got == "" && (err == nil || !strings.Contains(err.Error(), "relative to the page")):
			t.Errorf("%s reads %q on %q: %+v, %v; want no such file", c.who.Name, c.url, c.page, got, err)
		case c.got != "" && (err != nil || len(got) != 1 || !strings.HasSuffix(got[0].Text, "\n\n"+c.got)):
			t.Errorf("%s reads %q on %q: %+v, %v; want %q", c.who.Name, c.url, c.page, got, err, c.got)
		}
	}
}

// upload_file claims no id: one no task has gets neither a file nor a
// ticket, as a task its user doesn't see, and stays free for a new task's
// dialog. An id its user's own dialog claimed takes the file.
func TestUploadFileClaimsNoId(t *testing.T) {
	tl := uploadHrefsWiki(t)
	const id = "0a1b2c3d-0000-4000-8000-0000000000f1"
	send := func(who string, content ...string) error {
		_, err := writeHeld(tl, (*Tools).uploadFileTool, storeReadsArgs(append([]string{"filename", "a.txt", "page", id}, content...)...), "", access.AsUser(who))
		return err
	}
	for _, content := range [][]string{{"text", "x"}, nil} {
		if err := send("alice", content...); err == nil || err.Error() != noTaskWithID {
			t.Errorf("a file for no task's id, its content %q: %v", content, err)
		}
	}
	if _, err := tl.wk.Shared.TaskUploadPlace(access.AsUser("bob"), id, true); err != nil {
		t.Fatal("the id is alice's after a refused upload")
	}
	if err := send("bob", "text", "x"); err != nil {
		t.Errorf("bob's file for the task his dialog makes: %v", err)
	}
	// His ticket for it keeps the id alone: the task may be made in any space.
	clear(tl.wk.Shared.UploadTickets.ByHash)
	if err := send("bob"); err != nil || len(tl.wk.Shared.UploadTickets.ByHash) != 1 {
		t.Errorf("bob's ticket for it: %v", err)
	}
	for _, given := range tl.wk.Shared.UploadTickets.ByHash {
		if given.Task != id {
			t.Errorf("bob's ticket is for %q", given.Task)
		}
	}
	if err := send("alice", "text", "x"); err == nil || err.Error() != noTaskWithID {
		t.Errorf("alice's for it: %v", err)
	}
}

// An upload sent while its task's delete is under way: it saw the task, waits
// for the delete, then finds none, and says so in the landing's own words.
func TestUploadFileWaitingForItsTasksDeleteSaysToAddItAgain(t *testing.T) {
	t.Parallel()
	tl := uploadHrefsWiki(t)
	alice := access.AsUser("alice")
	var id string
	tl.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		id = wikitest.NewTask(ph, t, tl.wk, "alice", "Plan", false).ID
	})
	var got string
	var refused error
	done := make(chan struct{})
	tl.wk.Tasks.TaskFiles.Lock()
	go func() {
		defer close(done)
		got, refused = writeHeld(tl, (*Tools).uploadFileTool, storeReadsArgs("filename", "late.txt", "text", "x", "page", id), "", alice)
	}()
	select {
	case <-done:
		t.Error("the upload didn't wait for the delete")
	case <-time.After(200 * time.Millisecond):
	}
	// Deleted as DeleteTask does, whose lock this test holds.
	active, closed, err := tl.wk.Access.TaskFiles.ReadTaskForWriteLocked(alice, taskmodel.TaskRef{ID: id})
	if err == nil {
		active = tasklogic.SelectTasks(active, func(t *access.Task) bool { return t.ID != id })
		err = tl.wk.Access.TaskFiles.WriteBothLocked(alice, active, closed, commitwords.TaskDeleted.Say())
	}
	tl.wk.Tasks.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if refused == nil || !strings.Contains(refused.Error(), "moved or deleted meanwhile") {
		t.Errorf("a file for a task deleted meanwhile: %q, %v", got, refused)
	}
}
