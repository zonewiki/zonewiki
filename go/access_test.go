package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A visit to Private whose home is there doesn't wait for a page write.
func TestPrivateHomeDoesntWaitForWrites(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"private/alice/index": "# Alice\n"})
	s := *wk.Settings()
	s.Users = map[string]*wiki.User{"alice": {Name: "alice"}}
	wk.Current.Store(&s)
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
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
		t.Fatal("waited for PagesMu")
	}
}

// What UploadPath gives, for every door to an upload, is the file the name
// says in the place's uploads: no '\' (which leads out of the folder on
// Windows) or other name SafePath refuses, no file or folder reached
// through a symlink; validName refuses a '\' too.
func TestUploadPathIsTheNamesOwnFile(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	root := wk.Cfg.Data
	for _, dir := range []string{"_assets", "private/alice/_assets", "private/bob"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "private/alice/_assets/photo.png"), []byte("hers"), 0o666); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		"_assets/leak.png":    filepath.Join(root, "private/alice/_assets/photo.png"),
		"_assets/passwd.txt":  "/etc/passwd",
		"_assets/gone.png":    filepath.Join(root, "nowhere.png"),
		"private/bob/_assets": filepath.Join(root, "private/alice/_assets"),
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	shared, bob, alice := wiki.Everyone(), wiki.Place{Kind: wiki.OfUser, Name: "bob"}, wiki.Place{Kind: wiki.OfUser, Name: "alice"}
	for _, c := range []struct {
		p    wiki.Place
		name string
	}{
		{shared, "leak.png"}, {shared, "passwd.txt"}, {shared, "gone.png"}, {bob, "photo.png"}, {bob, "new.png"},
		{bob, `..\alice\_assets\photo.png`}, {shared, `a\..\..\private\alice\_assets\photo.png`},
		{shared, ".."}, {shared, ".git"}, {shared, "a/b.png"}, {shared, "pic."}, {shared, "pic "}, {shared, ""},
	} {
		if p, ok := wk.UploadPath(c.p, c.name); ok {
			t.Errorf("UploadPath(%v, %q) = %s", c.p, c.name, p)
		}
	}
	if p, ok := wk.UploadPath(alice, "photo.png"); !ok || p != filepath.Join(root, "private/alice/_assets/photo.png") {
		t.Errorf("her own upload: %q %v", p, ok)
	}
	if p, ok := wk.UploadPath(shared, "new.png"); !ok || p != filepath.Join(root, "_assets/new.png") {
		t.Errorf("a new shared upload: %q %v", p, ok)
	}
	if wiki.UploadName(`C:\Users\bob\pic.png`) != "" || wiki.UploadName("pic.") != "" || wiki.UploadName("dir/pic.png") != "pic.png" {
		t.Error("UploadName")
	}
	if validName(`..\..\etc\passwd`) {
		t.Error(`validName takes a '\'`)
	}
}
