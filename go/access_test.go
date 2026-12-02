package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func withUsers(t *testing.T, wk *wiki.Wiki, names ...string) {
	t.Helper()
	wk.Settings().Users = map[string]*wiki.User{}
	for _, n := range names {
		wk.Settings().Users[n] = &wiki.User{Name: n}
	}
}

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

// withGroups: users as "name" or "name:group,group", and the groups made of
// groups (group → what it includes), as a settings file would give them.
func withGroups(t *testing.T, wk *wiki.Wiki, includes map[string][]string, users ...string) {
	t.Helper()
	s := wk.Settings()
	s.Users, s.Includes = map[string]*wiki.User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &wiki.User{Name: name}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
}

// An asker that only reads (an assistant's read-only connection) sees what
// its user sees and changes nothing: the permission model says so itself,
// whichever door asks.
func TestAReadOnlyAskerChangesNothing(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"plans": "# Plans\n", "private/alice/diary": "# Diary\n", "private/bob/own": "# Own\n"})
	withUsers(t, wk, "alice", "bob")
	alice, reading := wiki.AsUser("alice"), wiki.Asker{Name: "alice", ReadOnly: true}
	for _, slug := range []string{"plans", "private/alice/diary"} {
		if !wk.CanSee(reading, slug) || !wk.CanWrite(alice, slug) {
			t.Errorf("%s: alice writes it, and reading she sees it", slug)
		}
		if wk.CanWrite(reading, slug) || !wk.ReadOnly(reading, slug) {
			t.Errorf("%s: written by an asker that only reads", slug)
		}
		if why := wk.ReadOnlyWhy(reading, slug).String(); why != wiki.MsgReadOnlyConnection.With().String() {
			t.Errorf("%s: told %q", slug, why)
		}
	}
	if wk.CanSee(reading, "private/bob/own") {
		t.Error("reading, alice sees bob's page")
	}
	if wk.MayWriteTasks(alice) != nil {
		t.Error("alice may not write tasks")
	}
	if rf, ok := wiki.RefusalOf(wk.MayWriteTasks(reading)); !ok || rf.Kind != wiki.RefusedReadOnly || rf.Text() != wiki.MsgReadOnlyConnection.With().String() {
		t.Errorf("tasks for an asker that only reads: %v", wk.MayWriteTasks(reading))
	}
	if !wk.ChangesNothing(reading) || wk.ChangesNothing(alice) {
		t.Error("ChangesNothing")
	}
	// The operations refuse, not only the doors.
	if err := wk.CreatePageOp(reading, "new", "# New\n", ""); err == nil {
		t.Error("a page made by an asker that only reads")
	}
	if _, _, _, err := wk.ChangePageOp(reading, "plans", "Update", "", func(string) (string, error) { return "# Changed\n", nil }); err == nil {
		t.Error("a page changed by an asker that only reads")
	}
	if _, err := wk.CreateTask(reading, wiki.JSONObj{"title": json.RawMessage(`"x"`)}, "Create task"); err == nil {
		t.Error("a task made by an asker that only reads")
	}
	if _, err := wk.ReorderTasks(reading, nil, wiki.OrderPos{At: "top"}, "Reorder tasks"); !refusedWith(err, wiki.RefusedReadOnly) {
		t.Errorf("tasks moved in the manual order by an asker that only reads: %v", err)
	}
	for _, tool := range toolsFor(wk).toolList(reading) {
		if name := tool["name"].(string); writeTool(name) {
			t.Errorf("an asker that only reads is given %s", name)
		}
	}
}

// What UploadPath gives, for every door to an upload, is the file the name
// says in the place's uploads: no '\' (which leads out of the folder on
// Windows) or other name SafePath refuses, no file or folder reached
// through a symlink; validName refuses a '\' too.
func TestUploadPathIsTheNamesOwnFile(t *testing.T) {
	wk := wikitest.New(t, nil)
	withUsers(t, wk, "alice", "bob")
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
