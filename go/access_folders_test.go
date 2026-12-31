package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Where the users' and the groups' folders are is asked of place.go
// (UserFolder, SpaceFolder, SpacesFolder, InUserFolder,
// InSpaceFolder, OwnerFolder, FolderOwner, its patterns): the paths,
// patterns and words built from its answers are pinned here as they are
// spelled, each with every case that could tell two ways of building them
// apart.

// What the commands and the settings say of spaces/ without users, as
// they said it.
func TestTheUsersFolderInTheCommandsWords(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	wikitest.Rewrite(t, wk.Store.ConfigPath(), "locale = fr\n")
	wk.Spaces.ReloadSettings()
	if got := wk.Store.SettingsError(); got != ".zone/config names no user now: a wiki that has users keeps at least one "+
		"(its files are theirs), so Zonewiki keeps the settings it had. "+
		"Restore .zone/config from a backup, or add a user (zonewiki user add NAME) (Zonewiki keeps its settings from before)" {
		t.Errorf("the reload: %q", got)
	}

	dir := t.TempDir()
	getenv := func(k string) string {
		if k == "ZONE_DATA" {
			return dir
		}
		return ""
	}
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n"); err != nil {
		t.Fatal(err)
	}
	user := func(input string, args ...string) (string, string) {
		var out, errs bytes.Buffer
		userMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return out.String(), errs.String()
	}
	// A wiki with users keeps one.
	if _, errs := user("", "remove", "alice"); errs != "zonewiki user: alice is the last user, and a wiki with users keeps one "+
		"(its spaces/ is theirs): add another first (zonewiki user add NAME), then remove alice.\n" {
		t.Errorf("remove alice: %q", errs)
	}
}

// user remove names, beside the personal space's folder, each private
// space's folder of the user's that holds something: those beside it
// (~/alice/journal beside ~/alice/home), none of another user's nor a
// folder no private space has (~/alice/Notes); the listing's error handed
// on (userSpacesBeside).
func TestUserRemoveNamesThePrivateSpacesBeside(t *testing.T) {
	listed := map[string][]string{
		"spaces/~": {"spaces/~/alice", "spaces/~/bob"},
		"~/alice":  {"~/alice/notes", "~/alice/home", "~/alice/journal", "~/alice/Notes", "~/alice/home/x"},
	}
	folders := func(under string) ([]string, error) { return listed[under], nil }
	want := []string{"~/alice/journal", "~/alice/notes"}
	if got, err := userSpacesBeside(folders, "alice"); err != nil || !slices.Equal(got, want) {
		t.Errorf("%v, %v; want %v", got, err, want)
	}
	failed := errors.New("unlisted")
	if _, err := userSpacesBeside(func(string) ([]string, error) { return nil, failed }, "alice"); err != failed {
		t.Errorf("a failed listing: %v, want it handed on", err)
	}
}

// user remove on a wiki kept in a store per space names alice's personal
// space's folder and each private space's beside it that holds a page,
// as the store lists them (the glue around userSpacesBeside): none of
// bob's.
func TestR7hUserRemoveNamesHerStoresFolders(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	wikitest.OnStores(t, wk, "main", "~/alice/home", "~/alice/journal", "~/bob/home", "~/bob/notes")
	for _, slug := range []string{"~/alice/home/index", "~/alice/journal/day", "~/bob/notes/n"} {
		wikitest.WritePageNow(t, wk, slug, "# P\n")
	}
	// The folder in format 4, alice's journal listed and her stores
	// repositories: user takes it as the start does (TakeFolder, its
	// stores read by its settings).
	for _, d := range []string{"~/alice/home", "~/alice/journal"} {
		if out, err := exec.Command("git", "init", "-q", filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(d))).CombinedOutput(); err != nil {
			t.Fatalf("git init %s: %v %s", d, err, out)
		}
		transferReposListed(t, wk.Store.Cfg.Data, d)
	}
	for rel, text := range map[string]string{store.FormatFileName: "4\n", people.SpaceFileName("~alice/journal"): "title = Journal\n"} {
		p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	getenv := func(k string) string {
		if k == "ZONE_DATA" {
			return wk.Store.Cfg.Data
		}
		return ""
	}
	var out, errs bytes.Buffer
	if code := userMain(wk, []string{"remove", "alice"}, getenv, strings.NewReader(""), &out, &errs); code != 0 || strings.Count(errs.String(), "\n") != 1 || !strings.Contains(errs.String(), "couldn't be counted") { // the main space isn't made
		t.Fatalf("remove alice: %d, %q", code, errs.String())
	}
	if want := "Their files stay in the wiki, seen by no one: ~/alice/home/, ~/alice/journal/. An admin deletes them with Delete for good… under Closed on Spaces; added again, alice has them back.\n"; !strings.HasSuffix(out.String(), want) {
		t.Errorf("remove alice said %q, want it to end %q", out.String(), want)
	}
}

// user remove says so where a private space's folder of theirs, made by
// hand, is left out of the folders the store lists.
func TestUserRemoveSaysAFolderMadeByHandIsntListed(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	wikitest.OnStores(t, wk, "main", "~/alice/home", "~/bob/home")
	data := wk.Store.Cfg.Data
	for _, key := range []string{"main", "~/alice/home", "~/bob/home"} {
		if out, err := exec.Command("git", "init", "-q", filepath.Join(data, filepath.FromSlash(key))).CombinedOutput(); err != nil {
			t.Fatalf("git init %s: %v %s", key, err, out)
		}
		transferReposListed(t, data, key)
	}
	for rel, text := range map[string]string{store.FormatFileName: "4\n", people.SpaceFileName("~alice/journal"): "title = Journal\n",
		"~/alice/journal/day.md": "# Day\n"} {
		p := filepath.Join(data, filepath.FromSlash(rel))
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o777), os.WriteFile(p, []byte(text), 0o666)); err != nil {
			t.Fatal(err)
		}
	}
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": data}[k] }
	var out, errs bytes.Buffer
	if code := userMain(wk, []string{"remove", "alice"}, getenv, strings.NewReader(""), &out, &errs); code != 0 {
		t.Fatalf("remove alice: %d, %q", code, errs.String())
	}
	if want := "alice's private spaces' folders couldn't be listed: one of them can't be read; the log says which\n"; errs.String() != want {
		t.Errorf("remove alice said %q, and on stderr %q, want %q", out.String(), errs.String(), want)
	}
}

// user remove before the wiki's first start, its folder holding the
// settings alone: the user is removed, and nothing is said of folders.
func TestUserRemoveBeforeTheFirstStart(t *testing.T) {
	dir := t.TempDir()
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n"); err != nil {
		t.Fatal(err)
	}
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	var out, errs bytes.Buffer
	code := userMain(wiki.NewWiki(), []string{"remove", "bob"}, getenv, strings.NewReader(""), &out, &errs)
	if code != 0 || errs.Len() != 0 || out.String() != "Removed bob from .zone/config.\nNo open task in the main space is assigned to bob. Tasks in other spaces aren't counted.\n" {
		t.Errorf("remove bob: %d, %q, %q", code, out.String(), errs.String())
	}
}
