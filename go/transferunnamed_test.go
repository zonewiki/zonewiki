package main

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wikiarchive"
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

// The main space's list never comes out of an export and an import wider
// than it was, in a wiki not named yet, with users in its settings and
// without, taken with --users-only too: a list that can be read comes with
// its entries that name someone here, so a later user is in nothing by a
// name alone; one that names no one here, or was over 1 MB, arrives
// empty, which the import says, as left out only where the archive's named
// somebody. Naming the wiki leaves each as it is.
// Without a file the naming writes the first list, everyone's.
func TestTransferUnnamedMainsListNeverWider(t *testing.T) {
	userAddLostSkip(t)
	hash := people.HashPassword("p")
	config := "[user alice]\npassword = " + hash + "\nrole = admin\n[user bob]\npassword = " + hash + "\n"
	main := people.SpaceFileName(place.MainSpaceFile)
	const closed = "Left out: who is in the main space, as its list in the archive names no one here: the space is no one's until an admin says who is in it"
	const nobody = "Nobody is in the main space, as in the archive (an export leaves a list over 1 MB so): an admin says who is in it on Spaces."
	type arrives struct{ file, alice, bob string } // what each may do in the main space: "", reads, writes
	for name, tc := range map[string]struct {
		text              string
		users, without    arrives
		shut, shutWithout string // what the import says of a list that takes in no one
	}{
		"narrowed":         {"members = admins:owns\n", arrives{"members = admins:owns", "writes", ""}, arrives{"members = admins:owns", "writes", ""}, "", ""},
		"all read":         {"members = everyone:reads\n", arrives{"members = everyone:reads", "reads", "reads"}, arrives{"members = everyone:reads", "reads", "reads"}, "", ""},
		"bob and admins":   {"members = bob:writes, admins:reads\n", arrives{"members = bob:writes, admins:reads", "reads", "writes"}, arrives{"members = admins:reads", "reads", ""}, "", ""},
		"bob alone":        {"members = bob:writes\n", arrives{"members = bob:writes", "", "writes"}, arrives{"members =", "", ""}, "", closed},
		"no one":           {"members =\n", arrives{"members =", "", ""}, arrives{"members =", "", ""}, nobody, nobody},
		"over 1 MB":        {"members = admins:owns\n#" + strings.Repeat("x", 1<<20) + "\n", arrives{"members =", "", ""}, arrives{"members =", "", ""}, nobody, nobody},
		"no file, as ever": {"", arrives{"", "writes", "writes"}, arrives{"", "writes", "writes"}, "", ""},
	} {
		for _, flags := range [][]string{nil, {"--users-only"}} {
			for users, want := range map[string]arrives{config: tc.users, "": tc.without} {
				at := fmt.Sprintf("%s, users %v, %v", name, users != "", flags)
				dir, to := t.TempDir(), filepath.Join(t.TempDir(), "w")
				userAddLostStarted(t, dir, "").Settle()
				files := map[string]string{people.ConfigName(): users}
				if tc.text != "" {
					files[main] = tc.text
				}
				transferSpacesWrite(t, dir, files)
				file := transferSpacesExport(t, dir)
				var out, errs bytes.Buffer
				if code := importMain(wiki.NewWiki(), append(flags, file), transferSpacesEnv(to), strings.NewReader(""), &out, &errs); code != 0 {
					t.Fatalf("%s: the import: %d %s", at, code, errs.String())
				}
				shut := tc.shut
				if users == "" {
					shut = tc.shutWithout
				}
				for _, words := range []string{closed, nobody} {
					if said := strings.Contains(out.String(), words); said != (shut == words) {
						t.Errorf("%s: says %q: %v: %s", at, words, said, out.String())
					}
				}
				if shut == nobody && strings.Contains(out.String(), "Left out: who is in the main space") {
					t.Errorf("%s: said to be left out: %s", at, out.String())
				}
				got, err := os.ReadFile(filepath.Join(to, filepath.FromSlash(main)))
				if strings.TrimSpace(string(got)) != want.file || (err != nil) != (want.file == "") {
					t.Errorf("%s: arrives as %q (%v), want %q", at, got, err, want.file)
				}
				wk := userAddLostStarted(t, to, config) // its first users, and a start that names it
				if got := userAddLostText(t, to, store.FormatFileName); got != "4\n" {
					t.Errorf("%s: not named: %q", at, got)
				}
				for user, may := range map[string]string{"alice": want.alice, "bob": want.bob} {
					u := access.AsUser(user)
					sees, writes := wk.Access.Sees(place.Everyone(), u), wk.Access.Writes(place.Everyone(), u)
					if sees != (may != "") || writes != (may == "writes") {
						t.Errorf("%s: %s reads the main space: %v, writes: %v, want %q", at, user, sees, writes, may)
					}
				}
				wk.Settle()
				before, _ := os.ReadFile(filepath.Join(to, filepath.FromSlash(main)))
				if err := transferSpacesImport(t, file, to, flags...); err == nil || !strings.Contains(err.Error(), "never adds to one") {
					t.Errorf("%s: imported again over it: %v", at, err)
				}
				if after, _ := os.ReadFile(filepath.Join(to, filepath.FromSlash(main))); !bytes.Equal(before, after) {
					t.Errorf("%s: a second import made %q of %q", at, after, before)
				}
			}
		}
	}
}

// An export that leaves the main space's list out for its size says that
// the space is no one's where the file is imported; a made space's, whose
// pages would come without it, refuses the export.
func TestExportSaysMainsListTooBigClosesIt(t *testing.T) {
	big := "members = alice:owns\n#" + strings.Repeat("x", 1<<20) + "\n"
	data := transferSpacesWiki(t, nil)
	transferSpacesWrite(t, data, map[string]string{people.SpaceFileName(place.MainSpaceFile): big})
	var warned bytes.Buffer
	r, _ := exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, io.Discard, &warned)
	if err := exportWiki(wiki.NewWiki(), r, transferSpacesEnv(data)); err != nil {
		t.Fatal(err)
	}
	if got := warned.String(); !strings.Contains(got, ".zone/spaces/main is too big") || !strings.Contains(got, "the main space is no one's until an admin says who is in it") {
		t.Errorf("the export said %q", got)
	}
	transferSpacesWrite(t, data, map[string]string{people.SpaceFileName("dev"): big})
	r, _ = exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, io.Discard, io.Discard)
	if err := exportWiki(wiki.NewWiki(), r, transferSpacesEnv(data)); err == nil || !strings.Contains(err.Error(), "dev is of the space dev, whose file (who is in it) doesn't come along") {
		t.Errorf("dev's file over 1 MB: %v, want refused", err)
	}
}

// An archive without the main space's file, as an older Zonewiki's export
// left one over 1 MB out: where the log of the spaces' changes names it,
// or can't be read to its end, the import writes an empty list, which the
// naming leaves no one's; where nothing tells of one, the import says that
// every user will write there.
func TestImportWithoutMainsFile(t *testing.T) {
	userAddLostSkip(t)
	config := "[user alice]\npassword = " + people.HashPassword("p") + "\nrole = admin\n"
	main := people.SpaceFileName(place.MainSpaceFile)
	line := `{"at":"2026-01-02T03:04:05Z","by":"","space":"%s","added":["admins:owns"]}` + "\n"
	for name, tc := range map[string]struct {
		log  string
		shut bool
	}{
		"named in the log": {fmt.Sprintf(line, "main"), true},
		"a line too long":  {strings.Repeat("x", 1<<20+1) + "\n", true},
		"a line cut off":   {`{"at":"2026-01-02T0` + fmt.Sprintf(line, "main") + fmt.Sprintf(line, "dev"), true},
		"another space's":  {fmt.Sprintf(line, "dev"), false},
		"no log":           {"", false},
	} {
		for _, users := range []string{config, ""} {
			dir, to := t.TempDir(), filepath.Join(t.TempDir(), "w")
			userAddLostStarted(t, dir, "").Settle()
			files := map[string]string{people.ConfigName(): users}
			if tc.log != "" {
				files[people.StateDirName+"/"+people.SpacesLogName] = tc.log
			}
			transferSpacesWrite(t, dir, files)
			var out, errs bytes.Buffer
			if code := importMain(wiki.NewWiki(), []string{transferSpacesExport(t, dir)}, transferSpacesEnv(to), strings.NewReader(""), &out, &errs); code != 0 {
				t.Fatalf("%s: the import: %d %s", name, code, errs.String())
			}
			at := fmt.Sprintf("%s, users %v", name, users != "")
			closed := strings.Contains(out.String(), "the space is no one's until an admin says who is in it")
			open := strings.Contains(out.String(), "every user it gets may read and write there")
			if closed != tc.shut || open == tc.shut {
				t.Errorf("%s: said closed: %v, open: %v: %s", at, closed, open, out.String())
			}
			if got, _ := os.ReadFile(filepath.Join(to, filepath.FromSlash(main))); (string(got) == "members =\n") != tc.shut {
				t.Errorf("%s: arrives as %q", at, got)
			}
			wk, alice := userAddLostStarted(t, to, config), access.AsUser("alice")
			if sees, writes := wk.Access.Sees(place.Everyone(), alice), wk.Access.Writes(place.Everyone(), alice); sees == tc.shut || writes == tc.shut {
				t.Errorf("%s: alice reads the main space: %v, writes: %v", at, sees, writes)
			}
		}
	}
}

// A hand-made archive with a link in place of the main space's file, which
// isn't unpacked: closed where the log names the file; with a link in
// place of the log too, the import says that every user will write there.
func TestImportALinkForMainsFile(t *testing.T) {
	userAddLostSkip(t)
	dir := t.TempDir()
	userAddLostStarted(t, dir, "").Settle()
	main, log := people.SpaceFileName(place.MainSpaceFile), people.StateDirName+"/"+people.SpacesLogName
	transferSpacesWrite(t, dir, map[string]string{main: "members = admins:owns\n",
		log: `{"at":"2026-01-02T03:04:05Z","by":"","space":"main","added":["admins:owns"]}` + "\n"})
	whole, err := os.ReadFile(transferSpacesExport(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		links []string
		file  string
		said  string
	}{
		{[]string{main}, "members =\n", "the space is no one's until an admin says who is in it"},
		{[]string{main, log}, "", "every user it gets may read and write there"},
	} {
		linked := 0
		b := transferFormatEdited(t, whole, func(h *tar.Header, body []byte) []byte {
			if !slices.Contains(tc.links, strings.TrimPrefix(h.Name, wikiarchive.Top+"/")) {
				return body
			}
			linked++
			h.Typeflag, h.Linkname = tar.TypeSymlink, "elsewhere"
			return nil
		})
		file, to := filepath.Join(t.TempDir(), "w.tar.gz"), filepath.Join(t.TempDir(), "w")
		if err := os.WriteFile(file, b, 0o600); err != nil || linked != len(tc.links) {
			t.Fatalf("%v: %d linked, %v", tc.links, linked, err)
		}
		var out, errs bytes.Buffer
		if code := importMain(wiki.NewWiki(), []string{file}, transferSpacesEnv(to), strings.NewReader(""), &out, &errs); code != 0 {
			t.Fatalf("%v: the import: %d %s", tc.links, code, errs.String())
		}
		if got, _ := os.ReadFile(filepath.Join(to, filepath.FromSlash(main))); string(got) != tc.file || !strings.Contains(out.String(), tc.said) {
			t.Errorf("%v: arrives as %q, said %s", tc.links, got, out.String())
		}
	}
}

// A named wiki whose one list, the main space's, is empty: the import says
// that nobody is in it, as in the archive, not that anything was left out
// or that the archive holds no list.
func TestImportSaysMainsEmptyListOnce(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	files := filepath.Join(data, people.StateDirName, people.SpaceFilesDir)
	for _, gone := range []string{filepath.Join(files, "dev"), filepath.Join(data, "dev")} {
		if err := os.RemoveAll(gone); err != nil {
			t.Fatal(err)
		}
	}
	transferSpacesWrite(t, data, map[string]string{people.SpaceFileName(place.MainSpaceFile): "members =\n"})
	var out, errs bytes.Buffer
	if code := importMain(wiki.NewWiki(), []string{transferSpacesExport(t, data)}, transferSpacesEnv(filepath.Join(t.TempDir(), "w")), strings.NewReader(""), &out, &errs); code != 0 {
		t.Fatalf("the import: %d %s", code, errs.String())
	}
	if got := out.String(); strings.Count(got, "Nobody is in the main space, as in the archive") != 1 || strings.Contains(got, "Left out") || strings.Contains(got, "holds no space's member list") {
		t.Errorf("the import said %s", got)
	}
}
