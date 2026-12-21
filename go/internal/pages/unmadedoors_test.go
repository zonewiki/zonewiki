package pages

// The doors of a page or a file in a listed place whose store isn't made
// yet (design 6e-unmade, part 2), on the probe's places read from the
// wiki's folders (nameRefusalPagesOn): the first write makes the store,
// what is on disk at the place is never written over.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/probetest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// unmadeDoorsPages: nameRefusalPages's wiki in format 4, its stores read
// from its folders as a start reads them (TakeFolder, StartStores) and
// made by their first write (the probe's Page in each of its Stores, and
// main/sub/p), so its listed places are stores a first write makes, as on
// a server.
func unmadeDoorsPages(t *testing.T) (*Pages, *probetest.Probe) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if store.OpenerInUse() != nil {
		t.Skip("the stores of format 4 are folders on disk")
	}
	pg := testPages(t, nil)
	storetest.GitOn(t, pg.Store) // main alone, which a start makes: the other places are the first writes' to make
	s := pg.Settings()
	s.Users = map[string]*people.User{}
	for _, name := range probetest.Users() {
		s.Users[name] = &people.User{Name: name, Role: people.RoleEditor}
	}
	s.JoinGroups()
	for name, text := range probetest.SpaceFiles() {
		writeSpace(t, pg, name, text)
	}
	pg.Cfg.Caps.History = true
	if err := os.WriteFile(filepath.Join(pg.Cfg.Data, store.FormatFileName), []byte("4\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := pg.TakeFolder(pg.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.StartStores(pg.Settings()); err != nil {
		t.Fatal(err)
	}
	pg.PageStore() // opened, as the server's first request opens it
	rels := []string{"main/sub/p.md"}
	for _, k := range probetest.Stores() {
		rels = append(rels, k+"/"+probetest.Page+".md")
	}
	for _, rel := range rels {
		text := "# P\n"
		if _, err := pg.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Write " + rel, AsksNoRoom: true,
			Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatalf("the first write of %s: %v", rel, err)
		}
	}
	pr := probetest.New(t)
	pg.Routed = pr.Routed
	return pg, pr
}

// unmadeDoorsMade: the store key's repository is made on disk.
func unmadeDoorsMade(t *testing.T, pg *Pages, key string) bool {
	t.Helper()
	_, err := os.Lstat(filepath.Join(pg.Cfg.Data, filepath.FromSlash(key), ".git"))
	return err == nil
}

// unmadeDoorsThere: the page slug is in the wiki's store.
func unmadeDoorsThere(pg *Pages, slug string) bool {
	there, err := storage.Exists(context.Background(), pg.PageStore(), slug)
	return err == nil && there
}

// unmadeDoorsUpload: alice's upload of text as name into the space f.
func unmadeDoorsUpload(t *testing.T, pg *Pages, f, name, text string, seen shared.UploadSeen) error {
	t.Helper()
	return pg.StoreUpload(sharedtest.HoldPages(t, pg), probetest.Alice, access.SpacePlace(f), name,
		bytes.NewReader([]byte(text)), "", seen)
}

// An upload into a listed space not made yet by bob, no member, is
// refused and makes nothing; alice's, a member's, makes its store and
// lands (check F8).
func TestUnmadeDoorsUploadMakesTheStore(t *testing.T) {
	pg, _ := unmadeDoorsPages(t)
	f := probetest.Spaces.Unmade
	seen, there, err := pg.SeeUpload(access.SpacePlace(f), "a.txt")
	if err != nil || there {
		t.Fatalf("SeeUpload into %s: %v, there %v", f, err, there)
	}
	var bobs error
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		bobs = pg.StoreUpload(ph, probetest.Bob, access.SpacePlace(f), "a.txt", bytes.NewReader([]byte("bob\n")), "", seen)
	})
	if bobs == nil {
		t.Errorf("bob's upload into %s landed", f)
	}
	if _, err := os.Lstat(filepath.Join(pg.Cfg.Data, filepath.FromSlash(f))); err == nil {
		t.Errorf("%s appeared at bob's upload", f)
	}
	if err := unmadeDoorsUpload(t, pg, f, "a.txt", "hello\n", seen); err != nil {
		t.Fatalf("upload into %s: %v", f, err)
	}
	if !unmadeDoorsMade(t, pg, f) {
		t.Errorf("%s: no repository after the upload", f)
	}
	rel, _ := pg.UploadPath(access.SpacePlace(f), "a.txt")
	if b, err := os.ReadFile(filepath.Join(pg.Cfg.Data, filepath.FromSlash(rel))); err != nil || string(b) != "hello\n" {
		t.Errorf("the upload: %q, %v", b, err)
	}
}

// A file put by hand where an upload into a listed space not made yet
// goes is never read as "not there": SeeUpload and StoreUpload refuse,
// the file is kept as it was, and no store is made (review
// rps-6e-dotgit 1, the medium), with history and without (where the
// landing would keep the folder as the store, its files as they are).
func TestUnmadeDoorsUploadKeepsAHandFile(t *testing.T) {
	for _, history := range []bool{true, false} {
		t.Run(fmt.Sprintf("history=%v", history), func(t *testing.T) { unmadeDoorsHandFile(t, history) })
	}
}

// unmadeDoorsHandFile: TestUnmadeDoorsUploadKeepsAHandFile, the wiki's
// history on or off once its made stores are made.
func unmadeDoorsHandFile(t *testing.T, history bool) {
	pg, _ := unmadeDoorsPages(t)
	pg.Cfg.Caps.History = history
	f := probetest.Spaces.Unmade
	rel, ok := pg.UploadPath(access.SpacePlace(f), "a.txt")
	if !ok {
		t.Fatal("no upload path")
	}
	hand := filepath.Join(pg.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(hand), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hand, []byte("by hand\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	seen, there, err := pg.SeeUpload(access.SpacePlace(f), "a.txt")
	if _, ok := refusal.RefusalOf(err); !ok && !there {
		t.Errorf("SeeUpload over a hand file in %s: %v, there %v; want it refused or there", f, err, there)
	}
	if err := unmadeDoorsUpload(t, pg, f, "a.txt", "upload\n", seen); err == nil {
		t.Errorf("an upload over a hand file in %s landed", f)
	}
	if b, _ := os.ReadFile(hand); string(b) != "by hand\n" {
		t.Errorf("the hand file holds %q", b)
	}
	if unmadeDoorsMade(t, pg, f) {
		t.Errorf("%s: a repository made over the hand file", f)
	}
}

// The first page of a listed space and of a private space not made yet
// is written by its member, and makes its store; a page moved into such
// a space lands there; carol's first visit of her home, whose store
// isn't made, makes it (EnsurePrivateHome, check F7, T01); a move to a
// space no list names keeps its refusal.
func TestUnmadeDoorsFirstPages(t *testing.T) {
	pg, _ := unmadeDoorsPages(t)
	ph := sharedtest.HoldPages(t, pg)
	for _, slug := range []string{probetest.Private.Unmade + "/first"} {
		if err := pg.CreatePageOp(ph, probetest.Alice, slug, "# First\n", ""); err != nil {
			t.Errorf("CreatePageOp(%s): %v", slug, err)
		}
	}
	if !unmadeDoorsMade(t, pg, probetest.Private.Unmade) {
		t.Errorf("%s: no repository after its first page", probetest.Private.Unmade)
	}
	to := probetest.Spaces.Unmade + "/p"
	if _, _, err := pg.RenamePageOp(ph, probetest.Alice, "main/sub/p", to, "", yesTo(pg, probetest.Alice, "main/sub/p", to)); err != nil {
		t.Errorf("move into %s: %v", to, err)
	}
	if !unmadeDoorsThere(pg, to) || unmadeDoorsThere(pg, "main/sub/p") {
		t.Errorf("after the move: %s there %v, main/sub/p there %v", to, unmadeDoorsThere(pg, to), unmadeDoorsThere(pg, "main/sub/p"))
	}
	slug, err := pg.EnsurePrivateHome(ph, access.AsUser("carol"), "")
	if err != nil || slug != probetest.Homes.Unmade+"/index" || !unmadeDoorsThere(pg, slug) {
		t.Errorf("carol's first visit of her home: %q, %v, there %v", slug, err, unmadeDoorsThere(pg, slug))
	}
	if _, _, err := pg.CheckRename(probetest.Alice, to, probetest.Spaces.Absent+"/p", ""); err == nil {
		t.Errorf("a move into %s, on no list, not refused", probetest.Spaces.Absent)
	}
}

// Before the first write of a listed store not made yet, a page there
// has no draft and no other author, never an error (check F6, T02): the
// editor's open asks it of a new page.
func TestUnmadeDoorsNoDraftYet(t *testing.T) {
	pg, _ := unmadeDoorsPages(t)
	for _, slug := range []string{probetest.Spaces.Unmade + "/x", probetest.Homes.Unmade + "/index"} {
		if d, err := pg.Draft(slug + ".md"); err != nil || len(d.Writers) != 0 {
			t.Errorf("Draft(%s): %+v, %v; want none", slug, d, err)
		}
		path := pg.PagePathKey(slug)
		if path == "" {
			t.Fatalf("%s has no name", slug)
		}
		if a := pg.OtherAuthor(path, "alice"); a != "" {
			t.Errorf("OtherAuthor(%s) = %q", slug, a)
		}
	}
	if _, err := pg.Draft(probetest.Spaces.Absent + "/x.md"); err == nil || errors.Is(err, storage.ErrNotExist) && !strings.Contains(err.Error(), "can't be told") {
		t.Errorf("Draft in a place on no list: %v; want the writer untold", err)
	}
}

// A stray folder at carol's home, whose store isn't made yet, fails her
// visit of /private with an error (EnsurePrivateHome): nothing is made,
// the folder is left as it was (review 6e-unmade 2, L2: a read there
// fails closed).
func TestUnmadeDoorsStrayFolderAtAHome(t *testing.T) {
	pg, _ := unmadeDoorsPages(t)
	stray := filepath.Join(pg.Cfg.Data, filepath.FromSlash(probetest.Homes.Unmade))
	if err := os.MkdirAll(stray, 0o777); err != nil {
		t.Fatal(err)
	}
	slug, err := pg.EnsurePrivateHome(sharedtest.HoldPages(t, pg), access.AsUser("carol"), "")
	if err == nil {
		t.Errorf("carol's visit over a stray folder at her home: %q, no error", slug)
	}
	if ents, err := os.ReadDir(stray); err != nil || len(ents) != 0 {
		t.Errorf("the stray folder: %v, %v; want it empty, as it was", ents, err)
	}
}
