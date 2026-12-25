package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// A wiki not named yet, exported and imported, is not named yet where it
// arrives: its format file says so, and the import doesn't say that it
// wants its users back. A named one's arrives as 4, without the word.
func TestTransferUnnamedStaysUnnamed(t *testing.T) {
	userAddLostSkip(t)
	for _, format := range []string{"4 unnamed\n", "4\n"} {
		dir := t.TempDir()
		userAddLostStarted(t, dir, "").Settle()
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(store.FormatFileName)), []byte(format), 0o600); err != nil {
			t.Fatal(err)
		}
		file, to := transferSpacesExport(t, dir), filepath.Join(t.TempDir(), "w")
		var out, errs bytes.Buffer
		getenv := func(k string) string { return map[string]string{"ZONE_DATA": to}[k] }
		if code := importMain(wiki.NewWiki(), []string{file}, getenv, strings.NewReader(""), &out, &errs); code != 0 {
			t.Fatalf("%q: the import: %d %s", format, code, errs.String())
		}
		if got := userAddLostText(t, to, store.FormatFileName); got != format {
			t.Errorf("%q arrives as %q", format, got)
		}
		if wanted := strings.Contains(out.String(), "Zonewiki doesn't start on it without"); wanted != (format == "4\n") {
			t.Errorf("%q: its users said wanted: %v: %s", format, wanted, out.String())
		}
	}
}

// An export of a wiki whose format file can't be read is refused: the
// archive can't say its format, nor whether it is named.
func TestTransferUnnamedUnreadRefuses(t *testing.T) {
	userAddLostSkip(t)
	dir := t.TempDir()
	wk := userAddLostStarted(t, dir, "")
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(store.FormatFileName)), []byte("4 un\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &exportRun{}
	if err := r.readFormat(wk); err == nil || !strings.Contains(err.Error(), "whether the wiki is named") {
		t.Errorf("%v, want refused", err)
	}
}

// The main space's file that can't be read stays no one's through the
// naming of a wiki not named yet, started where it is and moved by an
// export and an import first, with users in its settings and without: the
// naming's first list (everyone writes) never takes its place. After a
// move the file is an empty list, which an admin fills.
func TestTransferUnnamedKeepsMainsBrokenFileClosed(t *testing.T) {
	userAddLostSkip(t)
	hash := people.HashPassword("p")
	config := "[user alice]\npassword = " + hash + "\nrole = admin\n[user bob]\npassword = " + hash + "\n"
	main := people.SpaceFileName(place.MainSpaceFile)
	for name, text := range map[string]string{"a key of no space": "members = everyone:writes\nopen = yes\n", "emptied": ""} {
		for _, users := range []string{config, ""} {
			for _, moved := range []bool{false, true} {
				dir := t.TempDir()
				userAddLostStarted(t, dir, "").Settle()
				transferSpacesWrite(t, dir, map[string]string{main: text, people.ConfigName(): users,
					".zone/spaces.log": `{"at":"2026-01-02T03:04:05Z","by":"","space":"main","added":["admins:owns"]}` + "\n"})
				if moved {
					to := filepath.Join(t.TempDir(), "w")
					var out, errs bytes.Buffer
					if code := importMain(wiki.NewWiki(), []string{transferSpacesExport(t, dir)}, transferSpacesEnv(to), strings.NewReader(""), &out, &errs); code != 0 {
						t.Fatalf("%s: the import: %d %s", name, code, errs.String())
					}
					if !strings.Contains(out.String(), "the space is no one's until an admin says who is in it") || strings.Contains(out.String(), "Who is in each space came along") {
						t.Errorf("%s: the import said %s", name, out.String())
					}
					if got := userAddLostText(t, to, main); got != "members =\n" {
						t.Errorf("%s: imported as %q", name, got)
					}
					dir = to
				}
				wk := userAddLostStarted(t, dir, config) // its first users, and a start that names it
				if got := userAddLostText(t, dir, store.FormatFileName); got != "4\n" {
					t.Errorf("%s: not named: %q", name, got)
				}
				for _, user := range []string{"alice", "bob"} {
					u := access.AsUser(user)
					if sees, writes := wk.Access.Sees(place.Everyone(), u), wk.Access.Writes(place.Everyone(), u); sees || writes {
						t.Errorf("%s, users %v, moved %v: %s reads the main space: %v, writes: %v", name, users != "", moved, user, sees, writes)
					}
				}
				if !wk.Spaces.ManagesSpace(access.AsUser("alice"), place.MainSpaceFile) {
					t.Errorf("%s, moved %v: no admin can say who is in it", name, moved)
				}
			}
		}
	}
}
