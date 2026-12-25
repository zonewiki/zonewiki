package pages

// The doors of a page or a file in a listed place whose store isn't made
// yet (design 6e-unmade, part 2), on the probe's places read from the
// wiki's folders (nameRefusalPagesOn): a write is refused and makes
// nothing, what is on disk at the place is never written over.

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
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/probetest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// unmadeDoorsPages: nameRefusalPages's wiki in format 4, its stores read
// from its folders as a start reads them (TakeFolder, StartUnmade), the
// probe's Stores made (MadeAlone) with its Page in each, and main/sub/p;
// its other listed places are stores not made yet.
func unmadeDoorsPages(t *testing.T) (*Pages, *probetest.Probe) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if storetest.KeptWhole() {
		t.Skip("the stores of format 4 are folders on disk")
	}
	pg := testPages(t, nil)
	storetest.GitOn(t, pg.Store) // main alone, before the places are listed
	s := pg.Settings()
	s.Users = map[string]*people.User{}
	for _, name := range probetest.Users() {
		s.Users[name] = &people.User{Name: name, Role: people.RoleEditor}
	}
	s.JoinGroups()
	for name, text := range probetest.SpaceFiles() {
		accesstest.WriteSpace(t, pg.Access, name, text)
	}
	pg.Cfg.Caps.History = true
	if err := os.WriteFile(filepath.Join(pg.Cfg.Data, store.FormatFileName), []byte("4\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := pg.TakeFolder(pg.Cfg); err != nil {
		t.Fatal(err)
	}
	storetest.StartUnmade(t, pg.Store, pg.Settings())
	storetest.MadeAlone(t, pg.Store, probetest.Stores()...)
	pg.PageStore() // opened, as the server's first request opens it
	rels := []string{"main/sub/p.md"}
	for _, k := range probetest.Stores() {
		rels = append(rels, k+"/"+probetest.Page+".md")
	}
	for _, rel := range rels {
		text := "# P\n"
		if _, err := pg.LandWrites(context.Background(), store.Landing{User: "alice", Message: commitwords.Subject("Write " + rel), AsksNoRoom: true,
			Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatalf("the page %s: %v", rel, err)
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
func unmadeDoorsUpload(ph shared.PagesHeld, pg *Pages, f, name, text string, seen shared.UploadSeen) error {
	return pg.StoreUpload(ph, probetest.Alice, access.SpacePlace(f), name,
		bytes.NewReader([]byte(text)), "", seen)
}

// An upload into a listed space not made yet is refused to alice, its
// member, and makes nothing; bob, no member, is told what he is for a space
// that isn't there (check F8).
func TestUnmadeDoorsUploadIsRefused(t *testing.T) {
	pg, _ := unmadeDoorsPages(t)
	f := probetest.Spaces.Unmade
	seen, there, err := pg.SeeUpload(access.SpacePlace(f), "a.txt")
	if err != nil || there {
		t.Fatalf("SeeUpload into %s: %v, there %v", f, err, there)
	}
	ph := sharedtest.HoldPages(t, pg)
	if err := unmadeDoorsUpload(ph, pg, f, "a.txt", "hello\n", seen); !errors.Is(err, storage.ErrStoreAway) || err.Error() != pagefiles.StoreAway(storage.ErrStoreAway).Error() {
		t.Errorf("alice's upload into %s: %v, want that nothing can be written there now", f, err)
	}
	var said []string
	for _, at := range []string{f, probetest.Spaces.Absent} {
		err := pg.StoreUpload(ph, probetest.Bob, access.SpacePlace(at), "a.txt", bytes.NewReader([]byte("bob\n")), "", seen)
		if err == nil || errors.Is(err, storage.ErrStoreAway) {
			t.Fatalf("bob's upload into %s: %v", at, err)
		}
		said = append(said, probetest.Swap(err.Error()))
	}
	if said[0] != said[1] {
		t.Errorf("bob is told %q of a space not made and %q of none", said[0], said[1])
	}
	for _, at := range []string{f, probetest.Spaces.Absent} {
		if _, err := os.Lstat(filepath.Join(pg.Cfg.Data, filepath.FromSlash(at))); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s appeared at an upload (%v)", at, err)
		}
	}
}

// A file put by hand where an upload into a listed space not made yet
// goes is never read as "not there", before the stores are read again and
// after: SeeUpload and StoreUpload refuse, the file is kept as it was, and no store is made (review rps-6e-dotgit 1, the medium), with
// history and without (where the landing would keep the folder as the
// store, its files as they are).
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
	ph := sharedtest.HoldPages(t, pg)
	for _, when := range []string{"at once", "the stores read again"} {
		if _, there, err := pg.SeeUpload(access.SpacePlace(f), "a.txt"); err == nil && !there {
			t.Errorf("%s: SeeUpload over a hand file in %s: not there; want it refused or there", when, f)
		}
		if err := unmadeDoorsUpload(ph, pg, f, "a.txt", "upload\n", shared.UploadSeen{}); err == nil {
			t.Errorf("%s: an upload over a hand file in %s landed", when, f)
		}
		storetest.StartUnmade(t, pg.Store, pg.Settings())
	}
	if b, _ := os.ReadFile(hand); string(b) != "by hand\n" {
		t.Errorf("the hand file holds %q", b)
	}
	if unmadeDoorsMade(t, pg, f) {
		t.Errorf("%s: a repository made over the hand file", f)
	}
}

// A page in a listed space, a private space or a home whose store isn't
// made yet is refused to its member as a part that couldn't be read: a new
// page, a page moved there (which stays where it was) and carol's first
// visit of her home; nothing is made. A move to a space no list names keeps
// its own refusal.
func TestUnmadeDoorsTakeNoPage(t *testing.T) {
	pg, _ := unmadeDoorsPages(t)
	ph := sharedtest.HoldPages(t, pg)
	refused := func(what string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), nameUnreadWhy) {
			t.Errorf("%s: %v, want %q", what, err, nameUnreadWhy)
		}
	}
	refused("a new page", pg.CreatePageOp(ph, probetest.Alice, probetest.Private.Unmade+"/first", "# First\n", ""))
	to := probetest.Spaces.Unmade + "/p"
	_, _, err := pg.RenamePageOp(ph, probetest.Alice, "main/sub/p", to, "", yesTo(pg, probetest.Alice, "main/sub/p", to))
	refused("a move", err)
	if !unmadeDoorsThere(pg, "main/sub/p") {
		t.Error("the page went from its place")
	}
	_, err = pg.EnsurePrivateHome(ph, access.AsUser("carol"), "")
	refused("carol's first visit of her home", err)
	for _, key := range []string{probetest.Private.Unmade, probetest.Spaces.Unmade, probetest.Homes.Unmade} {
		if unmadeDoorsMade(t, pg, key) {
			t.Errorf("%s: a repository made", key)
		}
	}
	if _, _, err := pg.CheckRename(probetest.Alice, "main/sub/p", probetest.Spaces.Absent+"/p", ""); err == nil || strings.Contains(err.Error(), nameUnreadWhy) {
		t.Errorf("a move into %s, on no list: %v, want its own refusal", probetest.Spaces.Absent, err)
	}
}

// A page in a listed store not made yet has no draft, never an error
// (check F6, T02).
func TestUnmadeDoorsNoDraftYet(t *testing.T) {
	pg, _ := unmadeDoorsPages(t)
	for _, slug := range []string{probetest.Spaces.Unmade + "/x", probetest.Homes.Unmade + "/index"} {
		if d, err := pg.Draft(slug + ".md"); err != nil || len(d.Writers) != 0 {
			t.Errorf("Draft(%s): %+v, %v; want none", slug, d, err)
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
