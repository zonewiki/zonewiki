package web

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/spaces"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A visit to Private whose home is there doesn't wait for a page write.
func TestPrivateHomeDoesntWaitForWrites(t *testing.T) {
	wk := wikitest.New(t, map[string]string{layouttest.Own("alice", "index"): "# Alice\n"})
	wikitest.WithUsers(t, wk, "alice")
	sharedtest.HoldPages(t, wk.Shared)
	done := make(chan int)
	go func() {
		mux := http.NewServeMux()
		web(wk).pageRoutes(mux) // as the route is registered
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, withUser(httptest.NewRequest("GET", "/private", nil), "alice"))
		done <- w.Code
	}()
	select {
	case code := <-done:
		if code != http.StatusFound {
			t.Errorf("%d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waited for the page lock")
	}
}

// What UploadPath gives, for every door to an upload, is the rel of the
// file the name says in the place's uploads: no '\' (which leads out of
// the folder on Windows) or other name SafePath refuses; a file or folder
// reached through a symlink is opened by no door (OpenUpload, StatUpload:
// an error, and not "not there"); validName refuses a '\' too.
func TestUploadPathIsTheNamesOwnFile(t *testing.T) {
	wikitest.OnDiskOnly(t, "links on the way to an upload")
	wk := wikitest.New(t, nil)
	root := wk.Store.Cfg.Data
	for _, dir := range []string{layouttest.Uploads(layouttest.Main), layouttest.Uploads(layouttest.Own("alice")), layouttest.Own("bob")} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, layouttest.Uploads(layouttest.Own("alice"), "photo.png")), []byte("hers"), 0o666); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		layouttest.Uploads(layouttest.Main, "leak.png"):   filepath.Join(root, layouttest.Uploads(layouttest.Own("alice"), "photo.png")),
		layouttest.Uploads(layouttest.Main, "passwd.txt"): "/etc/passwd",
		layouttest.Uploads(layouttest.Main, "gone.png"):   filepath.Join(root, "nowhere.png"),
		layouttest.Uploads(layouttest.Own("bob")):         filepath.Join(root, layouttest.Uploads(layouttest.Own("alice"))),
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	wikitest.WithUsers(t, wk, "alice", "bob") // the stores read again, their folders made above
	shared, bob, alice := place.Everyone(), wiki.Place{Kind: place.OfUser, Name: "bob"}, wiki.Place{Kind: place.OfUser, Name: "alice"}
	for _, c := range []struct {
		p    wiki.Place
		name string
	}{{shared, "leak.png"}, {shared, "passwd.txt"}, {shared, "gone.png"}, {bob, "photo.png"}, {bob, "new.png"}} {
		if f, err := wk.Shared.OpenUpload(c.p, c.name); err == nil || errors.Is(err, fs.ErrNotExist) {
			if f != nil {
				f.Close()
			}
			t.Errorf("OpenUpload(%v, %q) through a link: %v", c.p, c.name, err)
		}
		if _, err := wk.Shared.StatUpload(c.p, c.name); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("StatUpload(%v, %q) through a link: %v", c.p, c.name, err)
		}
	}
	for _, c := range []struct {
		p    wiki.Place
		name string
	}{
		{bob, `..\alice\_assets\photo.png`}, {shared, `a\..\..\private\alice\_assets\photo.png`},
		{shared, ".."}, {shared, ".git"}, {shared, "a/b.png"}, {shared, "pic."}, {shared, "pic "}, {shared, ""},
	} {
		if p, ok := wk.Shared.UploadPath(c.p, c.name); ok {
			t.Errorf("UploadPath(%v, %q) = %s", c.p, c.name, p)
		}
	}
	if p, ok := wk.Shared.UploadPath(alice, "photo.png"); !ok || p != layouttest.Uploads(layouttest.Own("alice"), "photo.png") {
		t.Errorf("her own upload: %q %v", p, ok)
	}
	if st, err := wk.Shared.StatUpload(alice, "photo.png"); err != nil || st.Size() != 4 || st.Name() != "photo.png" {
		t.Errorf("her own upload's facts: %v %v", st, err)
	}
	if p, ok := wk.Shared.UploadPath(shared, "new.png"); !ok || p != layouttest.Uploads(layouttest.Main, "new.png") {
		t.Errorf("a new shared upload: %q %v", p, ok)
	}
	if pagefiles.UploadName(`C:\Users\bob\pic.png`) != "" || pagefiles.UploadName("pic.") != "" || pagefiles.UploadName("dir/pic.png") != "pic.png" {
		t.Error("UploadName")
	}
	if validName(`..\..\etc\passwd`) {
		t.Error(`validName takes a '\'`)
	}
}

// The uploads kept in a user's or a group's folder are served by one route,
// GET /spaces/{space}/_assets/{file} (and /uploads/{space}/{file}), to who sees the place and to no one
// else (404, as for a file that isn't there): a user's folder by its "~",
// as the link spells it or percent-encoded, a group's by its name. The
// links Zonewiki writes (UploadURL) are what the route serves, and what
// lies in private/ or groups/ at the wiki's top is served to no one.
func TestSpaceUploadsAreServedToWhoSeesThePlace(t *testing.T) {
	wk := wikitest.New(t, nil)
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	for rel, text := range map[string]string{
		layouttest.Uploads(layouttest.Own("alice"), "a b.png"): "hers", layouttest.Uploads(layouttest.Space("dev"), "d.png"): "the group's",
		layouttest.Uploads(layouttest.Space("alice"), "g.png"): "the group alice's", layouttest.Uploads(layouttest.Own("ghost"), "x.png"): "no one's",
		"private/alice/_assets/a b.png": "from before", "groups/dev/_assets/d.png": "from before",
	} {
		wikitest.ByHand(t, wk, rel, &text)
	}
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob") // the stores read again, their folders made above
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	get := func(user, path string) (int, string) {
		t.Helper()
		w := httptest.NewRecorder()
		web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), user)
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.Host = "localhost:5000" // the Host check's
		req.AddCookie(w.Result().Cookies()[0])
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	hers := pagefiles.UploadURL(wk.Access.PlaceOf(layouttest.Own("alice", "x")), "a b.png")
	devs := pagefiles.UploadURL(wk.Access.PlaceOf(layouttest.Space("dev", "x")), "d.png")
	if hers != "/spaces/~alice/_assets/a%20b.png" || devs != "/spaces/dev/_assets/d.png" {
		t.Fatalf("the links: %s, %s", hers, devs)
	}
	for _, c := range []struct {
		user, path string
		want       string // "" for a 404 (or anything but the file)
	}{
		{"alice", hers, "hers"},
		{"alice", "/spaces/%7Ealice/_assets/a%20b.png", "hers"},
		{"alice", "/spaces/%7ealice/_assets/a%20b.png", "hers"},
		{"bob", hers, ""},
		{"bob", "/spaces/%7Ealice/_assets/a%20b.png", ""},
		{"bob", "/spaces/~bob/../~alice/_assets/a%20b.png", ""},
		{"alice", "/spaces/~Alice/_assets/a%20b.png", ""}, // a folder only folded to hers: as a link spells it, or not at all
		{"alice", "/spaces/alice/_assets/g.png", ""},      // the group alice's, which she isn't in
		{"alice", "/spaces/~ghost/_assets/x.png", ""},     // of no user
		{"alice", devs, "the group's"},
		{"bob", devs, ""},
		{"alice", "/spaces/~dev/_assets/d.png", ""},
		{"alice", "/private/alice/_assets/a%20b.png", ""},
		{"alice", "/groups/dev/_assets/d.png", ""},
		// The same places under /uploads/ (6a2): served alike, refused alike.
		{"alice", "/uploads/~alice/a%20b.png", "hers"},
		{"alice", "/uploads/%7Ealice/a%20b.png", "hers"},
		{"bob", "/uploads/~alice/a%20b.png", ""},
		{"bob", "/uploads/~bob/../~alice/a%20b.png", ""},
		{"bob", "/uploads/~bob%2F..%2F~alice/a%20b.png", ""},
		{"alice", "/uploads/~Alice/a%20b.png", ""},
		{"alice", "/uploads/alice/g.png", ""},
		{"alice", "/uploads/~ghost/x.png", ""},
		{"alice", "/uploads/dev/d.png", "the group's"},
		{"bob", "/uploads/dev/d.png", ""},
		{"alice", "/uploads/Dev/d.png", ""},
		{"alice", "/uploads/~dev/d.png", ""},
		{"alice", "/uploads/main/d.png", ""},     // the main space's own, not dev's
		{"alice", "/uploads/main/dev/d.png", ""}, // no space is under main
	} {
		code, body := get(c.user, c.path)
		if c.want == "" && code == http.StatusOK || c.want != "" && (code != http.StatusOK || body != c.want) {
			t.Errorf("%s GET %s: %d %q, want %q", c.user, c.path, code, body, c.want)
		}
	}
}

// GET /groups/{group} opens a group's home and nothing else: a user's
// folder named there ("~alice", as spaces/~/alice is hers) is no group's,
// so it is a 404 and nothing is written, to its user too.
func TestAGroupsHomeRouteTakesNoUsersFolder(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	get := func(path string) int {
		t.Helper()
		w := httptest.NewRecorder()
		web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), "alice")
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.Host = "localhost:5000" // the Host check's
		req.AddCookie(w.Result().Cookies()[0])
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for _, path := range []string{"/groups/~alice", "/groups/%7Ealice", "/groups/~alice?made"} {
		if code := get(path); code == http.StatusFound || code == http.StatusOK || code == http.StatusSeeOther {
			t.Errorf("GET %s: %d", path, code)
		}
	}
	if _, err := wk.Access.PageStore().Stat(context.Background(), "~/alice/home/index"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a group's home written into alice's folder: %v", err)
	}
	if code := get("/groups/dev"); code != http.StatusFound {
		t.Errorf("GET /groups/dev: %d", code)
	}
}

// An upload into a space that is being ended waits for the end (the
// page lock, which the end holds) and is refused after it: no file of it lands in
// the ended space, as no page does.
func TestAnUploadWaitsForTheEndOfItsSpace(t *testing.T) {
	wk := gardenWiki(t)
	code := endsDuring(t, wk, func() int {
		w := httptest.NewRecorder()
		r := withUser(httptest.NewRequest("POST", "/api/upload", nil), "alice")
		web(wk).saveUpload(w, r, "a.png", func(ph shared.PagesHeld, via string) error {
			return wk.Pages.StoreUpload(ph, userOf(r), wk.Access.PlaceOf(layouttest.Space("garden", "beds")), "a.png", strings.NewReader("png"), via, shared.UploadSeen{})
		})
		return w.Code
	})
	if code != http.StatusForbidden {
		t.Errorf("the upload: %d", code)
	}
	if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, layouttest.Uploads(layouttest.Space("garden"), "a.png"))); err == nil {
		t.Error("its file is in the ended space")
	}
}

// gardenWiki: a wiki with the user alice and the space garden she owns.
func gardenWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	if _, err := wk.Spaces.MakeSpaceOnHost("garden", []wiki.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}, false); err != nil {
		t.Fatal(err)
	}
	return wk
}

// endsDuring: write, started while alice ends the space garden (under
// the page lock, as its route holds it), its pages deleted: it waits for the
// end; what it answered after.
func endsDuring(t *testing.T, wk *wiki.Wiki, write func() int) int {
	t.Helper()
	alice := access.AsUser("alice")
	done := make(chan int)
	var err error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		go func() { done <- write() }()
		select {
		case <-done:
			t.Fatal("the write didn't wait for the end")
		case <-time.After(300 * time.Millisecond):
		}
		_, err = wk.Spaces.EndSpaceOp(ph, alice, "garden", spaces.SpacePagesDelete, "", "", "", false)
		_, err = wk.Spaces.EndSpaceOp(ph, alice, "garden", spaces.SpacePagesDelete, "", "", wikitest.AskDigest(t, err), false)
	})
	if err != nil {
		t.Fatal(err)
	}
	return <-done
}

// A restore or an import into a space that is being ended waits for the
// end (the page lock, as an upload does) and is refused after it: no task file
// of it lands in the ended space.
func TestATaskRestoreOrImportWaitsForTheEndOfItsSpace(t *testing.T) {
	for path, body := range map[string]string{
		"/api/tasks/restore": `{"tasks": [{"id": "SOW1", "title": "Sow the beans", "space": "garden"}]}`,
		"/api/tasks/import":  `{"file": {"tasks": [{"title": "Sow the beans", "space": "garden"}]}}`,
	} {
		t.Run(path, func(t *testing.T) {
			wk := gardenWiki(t)
			mux := http.NewServeMux()
			web(wk).tasksRoutes(mux) // as the routes are registered
			code := endsDuring(t, wk, func() int {
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, withUser(httptest.NewRequest("POST", path, strings.NewReader(body)), "alice"))
				return w.Code
			})
			if code < 400 {
				t.Errorf("%s: %d", path, code)
			}
			filepath.WalkDir(filepath.Join(wk.Store.Cfg.Data, layouttest.Space("garden")), func(p string, d os.DirEntry, err error) error {
				if b, _ := os.ReadFile(p); err == nil && !d.IsDir() && strings.Contains(string(b), "Sow the beans") {
					t.Errorf("a task file in the ended space: %s", p)
				}
				return nil
			})
		})
	}
}

// An upload is served from the file the store opened: a range of its
// bytes as asked (http.ServeContent seeks in it), and 404 for one reached
// through a link or in a folder that can't be looked into, never its bytes.
func TestAnUploadIsServedAsTheStoreOpensIt(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	root := wk.Store.Cfg.Data
	abc := "abcdef"
	wikitest.ByHand(t, wk, layouttest.Uploads(layouttest.Main, "a.txt"), &abc)
	sv := web(wk)
	serve := func(name, rng string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/_assets/"+name, nil)
		if rng != "" {
			r.Header.Set("Range", rng)
		}
		w := httptest.NewRecorder()
		sv.serveUploadFile(w, r, place.Everyone(), name)
		return w
	}
	if w := serve("a.txt", "bytes=1-2"); w.Code != http.StatusPartialContent || w.Body.String() != "bc" {
		t.Errorf("a range of a.txt: %d %q", w.Code, w.Body)
	}
	wikitest.OnDiskOnly(t, "a link to an upload")
	if err := os.Symlink(filepath.Join(root, layouttest.Uploads(layouttest.Main, "a.txt")), filepath.Join(root, layouttest.Uploads(layouttest.Main, "l.txt"))); err != nil {
		t.Fatal(err)
	}
	if w := serve("l.txt", ""); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "abc") {
		t.Errorf("a link's upload: %d %q", w.Code, w.Body)
	}
}
