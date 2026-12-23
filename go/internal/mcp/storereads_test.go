package mcp

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// storeReadsArgs: a tool's arguments, each a string.
func storeReadsArgs(kv ...string) jsonobj.Obj {
	o := jsonobj.Obj{}
	for i := 0; i+1 < len(kv); i += 2 {
		o[kv[i]], _ = json.Marshal(kv[i+1])
	}
	return o
}

// A page whose file can't be looked at (a folder in its place) is neither
// there nor missing to the tools: read_page answers an error, not "No
// page", and write_page makes no new page of its name.
func TestAPageThatCantBeLookedAtIsNoMissingPage(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a folder in a page file's place")
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n"})
	if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, "main", "b.md"), 0o777); err != nil {
		t.Fatal(err)
	}
	tl, user := toolsFor(wk), access.AsUser("")
	_, err := tl.readPage(storeReadsArgs("slug", "main/b"), "", user)
	if te := (*toolError)(nil); err == nil || errors.As(err, &te) {
		t.Errorf("read_page of a page that can't be looked at: %v", err)
	}
	_, err = writeHeld(tl, (*Tools).writePage, storeReadsArgs("slug", "main/b", "content", "# B\n"), "", user)
	if err == nil || !strings.Contains(err.Error(), "couldn't be told") {
		t.Errorf("write_page over a page that can't be looked at: %v", err)
	}
	if got, err := tl.readPage(storeReadsArgs("slug", "main/a"), "", user); err != nil || !strings.Contains(got, "# A") {
		t.Errorf("read_page a: %q, %v", got, err)
	}
}

// Where the pages can't be listed as a whole (the wiki's folder gone),
// list_pages answers an error, never a wiki without pages.
func TestListPagesSaysThePagesCouldntBeListed(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "the wiki's folder moved away under the files it lists")
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n"})
	tl, user := toolsFor(wk), access.AsUser("")
	if got, err := tl.listPages(jsonobj.Obj{}, "", user); err != nil || !strings.Contains(got, "a") {
		t.Fatalf("list_pages before: %q, %v", got, err)
	}
	gone := wk.Store.Cfg.Data + ".gone"
	if err := os.Rename(wk.Store.Cfg.Data, gone); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(gone, wk.Store.Cfg.Data) })
	if got, err := tl.listPages(jsonobj.Obj{}, "", user); err == nil {
		t.Errorf("list_pages: %q", got)
	}
}

// A page the user can't see is "No page" to the tools even where its file
// can't be looked at (a folder in its place): an error there would tell
// that something is.
func TestAPageNotSeenThatCantBeLookedAtIsNoPage(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{layouttest.Own("alice", "a"): "# A\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, layouttest.Own("bob", "x.md")), 0o777); err != nil {
		t.Fatal(err)
	}
	tl, alice := toolsFor(wk), access.AsUser("alice")
	for name, call := range map[string]func() (string, error){
		"read_page": func() (string, error) {
			return tl.readPage(storeReadsArgs("slug", layouttest.Own("bob", "x")), "", alice)
		},
		"watch_page": func() (string, error) {
			return tl.watchPageTool(storeReadsArgs("slug", layouttest.Own("bob", "x")), "", alice)
		},
		"write_page": func() (string, error) {
			return writeHeld(tl, (*Tools).writePage, storeReadsArgs("slug", layouttest.Own("bob", "x"), "content", "# X\n"), "", alice)
		},
	} {
		got, err := call()
		if te := (*toolError)(nil); !errors.As(err, &te) || strings.Contains(err.Error(), "couldn't be told") {
			t.Errorf("%s of bob's page that can't be looked at: %q, %v", name, got, err)
		} else if name != "write_page" && !strings.Contains(err.Error(), "No page") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// storeReadsFailing: a file's bytes that fail after n of them (an I/O
// error mid-read).
type storeReadsFailing struct{ n int }

func (r *storeReadsFailing) Read(p []byte) (int, error) {
	if r.n <= 0 {
		return 0, errors.New("input/output error")
	}
	k := min(len(p), r.n)
	for i := range p[:k] {
		p[i] = 'a'
	}
	r.n -= k
	return k, nil
}

// read_file of a file whose read fails midway answers the error, never the
// bytes read so far (or none) as the file's text; an image's too.
func TestReadFileSaysAFailedRead(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"notes.txt", "photo.png"} {
		got, err := fileToolContent(&storeReadsFailing{n: 10}, name, 100, "")
		if err == nil {
			t.Errorf("read_file of %s whose read fails: %+v, nil; want the error", name, got)
		}
	}
	if got, err := fileToolContent(strings.NewReader("hello"), "notes.txt", 5, ""); err != nil || len(got) != 1 || !strings.HasSuffix(got[0].Text, "\n\nhello") {
		t.Errorf("read_file of a readable text: %+v, %v", got, err)
	}
}

// upload_file's page that names a task's short id where the store can't
// say whether a page of that name is there (its folder taken, its stores
// not read yet) refuses: the file never goes with the task, whose readers
// may not be the page's.
func TestUploadFileToAPageThatCantBeLookedAtGoesWithNoTask(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "the stores of a wiki's folder")
	wk := wikitest.New(t, nil)
	var task *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "", "water the roses", false, "list", wikitest.TeamList(ph, t, wk, ""))
	})
	short := task.ID[:8]
	tl := toolsFor(wk)
	if id, isTask, err := tl.uploadTaskRef(access.AsUser(""), short); err != nil || !isTask || id != task.ID {
		t.Fatalf("the short id with no page of its name: %q %v %v", id, isTask, err)
	}
	if err := wk.Store.TakeFolder(wk.Store.Cfg); err != nil {
		t.Fatal(err)
	}
	id, isTask, err := tl.uploadTaskRef(access.AsUser(""), short)
	if te := (*toolError)(nil); err == nil || errors.As(err, &te) {
		t.Errorf("a page of the short id's name that can't be looked at: %q %v, %v; want the store's error", id, isTask, err)
	}
}
