package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wikiarchive"
)

// transferSpacesRepos: the repositories of transferSpacesWiki's wiki, by
// folder, each with its one page.
var transferSpacesRepos = map[string]string{"main": "home.md", "dev": "b.md", "~/alice/home": "c.md"}

// transferSpacesGit: git run in dir, a fixed author; its output.
func transferSpacesGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "gc.auto=0", "-c", "maintenance.auto=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.org",
		"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.org", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %q in %s: %v %s", args, dir, err, out)
	}
	return string(out)
}

// transferSpacesWrite: the files of files (rel: text) written in dir.
func transferSpacesWrite(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
}

// transferSpacesWiki: a folder of a wiki in format 4, a repository per
// store (main, the space dev, alice's home), each with a commit of its
// page and of what extra holds for it (folder: rel: text); the user
// alice and dev's space file in its settings. Skipped without git.
func transferSpacesWiki(t *testing.T, extra map[string]map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store is never split")
	}
	data := t.TempDir()
	transferSpacesWrite(t, data, map[string]string{
		store.FormatFileName:        "4\n",
		".zone/config":              "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n",
		people.SpaceFileName("dev"): "title = Dev\n",
	})
	for folder, page := range transferSpacesRepos {
		dir := filepath.Join(data, filepath.FromSlash(folder))
		files := map[string]string{page: "# " + folder + "\n"}
		for rel, text := range extra[folder] {
			files[rel] = text
		}
		transferSpacesWrite(t, dir, files)
		transferSpacesGit(t, dir, "init", "-q", "-b", "main")
		transferSpacesGit(t, dir, "add", "-A")
		transferSpacesGit(t, dir, "commit", "-q", "-m", "first")
		transferReposListed(t, data, folder)
	}
	return data
}

// transferSpacesEnv: the environment of a command on the wiki in data.
func transferSpacesEnv(data string) func(string) string {
	return func(k string) string { return map[string]string{"ZONE_DATA": data}[k] }
}

// transferSpacesExport: the wiki in data exported by the command's steps
// into a new file, its path.
func transferSpacesExport(t *testing.T, data string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "w.tar.gz")
	r, code := exportOptions([]string{"--output", out}, io.Discard, io.Discard)
	if r == nil {
		t.Fatalf("export options: %d", code)
	}
	if err := exportWiki(wiki.NewWiki(), r, transferSpacesEnv(data)); err != nil {
		t.Fatalf("export: %v", err)
	}
	return out
}

// transferSpacesImport: the archive file imported by the command's steps
// (flags first) into the new folder data; the import's error.
func transferSpacesImport(t *testing.T, file, data string, flags ...string) error {
	t.Helper()
	r, code, err := importOptions(append(flags, file), nil, io.Discard, io.Discard)
	if r == nil || err != nil {
		t.Fatalf("import options: %d %v", code, err)
	}
	return importWiki(wiki.NewWiki(), r, transferSpacesEnv(data))
}

// transferSpacesState: of the repository in dir, its first commit and
// its files with their blobs (git ls-files -s).
func transferSpacesState(t *testing.T, dir string) (first, files string) {
	t.Helper()
	return transferSpacesGit(t, dir, "rev-list", "--max-parents=0", "HEAD"), transferSpacesGit(t, dir, "ls-files", "-s")
}

// An export carries the last-change table, each file at its place under
// the archive's .zone/, for its owner alone.
func TestExportCarriesLastChange(t *testing.T) {
	dir := transferSpacesWiki(t, nil)
	tables := map[string]string{"dev.json": `{"root":"r","pages":{"b.md":{"author":"bob","email":"bob@example.com","at":1,"sha":"x"}}}` + "\n", "~/alice/home.json": "{}\n"}
	for name, text := range tables {
		transferSpacesWrite(t, dir, map[string]string{".zone/last-change/" + name: text})
	}
	f, err := os.Open(transferSpacesExport(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if name, ok := strings.CutPrefix(h.Name, "wiki/.zone/last-change/"); ok && h.Typeflag == tar.TypeReg {
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			found[name] = string(b)
			if h.Mode&0o077 != 0 {
				t.Errorf("%s: mode %o", name, h.Mode)
			}
		}
	}
	if !maps.Equal(found, tables) {
		t.Errorf("the archive's tables %q, want %q", found, tables)
	}
}

// A link in the last-change table's place, at a store's file, a user's
// folder or the whole table, stops the export, as a space's file that is
// one does: Zonewiki reads the table through it, and the archive would be
// without it.
func TestExportRefusesALastChangeLink(t *testing.T) {
	for _, link := range []string{".zone/last-change", ".zone/last-change/~", ".zone/last-change/dev.json"} {
		dir, away := transferSpacesWiki(t, nil), t.TempDir()
		transferSpacesWrite(t, away, map[string]string{"dev.json": "{}\n"})
		at := filepath.Join(dir, filepath.FromSlash(link))
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			t.Fatal(err)
		}
		to := away
		if strings.HasSuffix(link, ".json") {
			to = filepath.Join(away, "dev.json")
		}
		if err := os.Symlink(to, at); err != nil {
			t.Skip("no links here: ", err)
		}
		var out, errs bytes.Buffer
		file := filepath.Join(t.TempDir(), "w.tar.gz")
		if code := exportMain(wiki.NewWiki(), []string{"--output", file}, transferSpacesEnv(dir), &out, &errs); code != 1 || !strings.Contains(errs.String(), link+" is a link") {
			t.Errorf("%s: exit code %d, said %q", link, code, errs.String())
		}
	}
}

// An export of a wiki in format 4 takes its folder as the start does
// (TakeFolder) and clones every store's repository, a user's space's too:
// none is left out of the backup as the wiki's top would be its one
// repository.
func TestExportFormat4ListsEverySpace(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	wk := wiki.NewWiki()
	r, _ := exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, io.Discard, io.Discard)
	if err := r.openWiki(wk, transferSpacesEnv(data)); err != nil {
		t.Fatalf("export of a format-4 wiki: %v", err)
	}
	repos, err := exportRepos(wk)
	if err != nil {
		t.Fatal(err)
	}
	var folders []string
	for _, repo := range repos {
		folders = append(folders, repo.folder)
	}
	if want := []string{"dev", "main", "~/alice/home"}; !slices.Equal(folders, want) {
		t.Errorf("exported repositories %q, want %q", folders, want)
	}
}

// Where the settings of a format-4 wiki can't be read, which folders
// are its spaces can't be told: the export refuses, never a backup of
// fewer spaces.
func TestExportFormat4UnreadSettingsRefuse(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	transferSpacesWrite(t, data, map[string]string{".zone/config": "[user alice\n"})
	r, _ := exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, io.Discard, io.Discard)
	if err := r.openWiki(wiki.NewWiki(), transferSpacesEnv(data)); err == nil || !strings.Contains(err.Error(), "settings can't be read") {
		t.Errorf("an export with settings that can't be read: %v", err)
	}
}

// An export of a wiki per space refuses, naming them, the folders that
// hold a repository but are no store its settings list: its spaces'
// files gone (dev), a user the settings don't have (~/alice/home). The
// archive would leave them out, and a user keeping it as the backup
// would lose them. So does one whose repository isn't on .zone/repos
// (Zonewiki didn't make it), naming the adopt that takes it in.
func TestExportFormat4RefusesRepositoriesNoStoreListed(t *testing.T) {
	for name, tc := range map[string]struct {
		gone   string
		config string
		want   []string
	}{
		"not on the list":  {gone: ".zone/repos", want: []string{"dev", "main", "~/alice/home", "zonewiki space adopt"}},
		"no spaces' files": {gone: ".zone/spaces", want: []string{"dev"}},
		"no space file":    {gone: people.SpaceFileName("dev"), want: []string{"dev"}},
		"user not listed":  {config: "[user carol]\npassword = " + people.HashPassword("carol-pw") + "\n", want: []string{"~/alice/home"}},
		"both":             {gone: ".zone/spaces", config: "\n", want: []string{"dev", "~/alice/home"}},
	} {
		t.Run(name, func(t *testing.T) {
			data := transferSpacesWiki(t, nil)
			if tc.gone != "" {
				if err := os.RemoveAll(filepath.Join(data, filepath.FromSlash(tc.gone))); err != nil {
					t.Fatal(err)
				}
			}
			if tc.config != "" {
				transferSpacesWrite(t, data, map[string]string{".zone/config": tc.config})
			}
			r, _ := exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, io.Discard, io.Discard)
			err := r.openWiki(wiki.NewWiki(), transferSpacesEnv(data))
			if err == nil {
				t.Fatalf("an export over repositories no store listed went ahead")
			}
			for _, f := range tc.want {
				if !strings.Contains(err.Error(), f) || !strings.Contains(err.Error(), "no space or user") {
					t.Errorf("the refusal doesn't name %s as no store's: %v", f, err)
				}
			}
		})
	}
}

// Where the folder of the spaces' files can't be listed (a link that
// leads nowhere, a disk not mounted; no permission), or a user's folder in
// it, once the export has read the wiki's stores, it refuses, saying the
// folder and why: never an archive that says nothing of the member lists
// it is without. Nothing is left of it: no archive, no folder it was put
// together in. Nor does it write an archive no import takes, where the
// folder went once the stores were read (checkSpaces).
func TestExportRefusesSpacesFilesItCantList(t *testing.T) {
	unlisted := func(folder string) func(t *testing.T, spaces string) {
		return func(t *testing.T, spaces string) {
			if !modetest.FolderModeHolds(t) {
				t.Skip("a folder's mode holds back nobody here")
			}
			modetest.Unreadable(t, filepath.Join(spaces, folder))
		}
	}
	linked := func(name string) func(t *testing.T, spaces string) {
		return func(t *testing.T, spaces string) {
			p, away := filepath.Join(spaces, name), filepath.Join(t.TempDir(), "away")
			if err := errors.Join(os.Rename(p, away), os.Symlink(away, p)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, tc := range map[string]struct {
		away func(t *testing.T, spaces string)
		want string // in the refusal
	}{
		"a disk not mounted": {func(t *testing.T, spaces string) {
			disk := filepath.Join(t.TempDir(), "disk")
			if err := errors.Join(os.Rename(spaces, disk+".off"), os.Symlink(disk, spaces)); err != nil {
				t.Fatal(err)
			}
		}, ".zone/spaces can't be listed (it is a link that leads nowhere"},
		"no permission":                 {unlisted(""), ".zone/spaces can't be listed ("},
		"a user's folder no permission": {unlisted("~alice"), ".zone/spaces/~alice can't be read ("},
		"a user's folder a link":        {linked("~alice"), ".zone/spaces/~alice can't be read (it is a link"},
		"a made space's file a link":    {linked("dev"), ".zone/spaces/dev can't be read (it is a link"},
		"the main space's file a link":  {linked("main"), ".zone/spaces/main can't be read (it is a link"},
		"a private space's file a link": {linked("~alice/shed"), ".zone/spaces/~alice/shed can't be read (it is a link"},
		"a user's folder not searchable": {func(t *testing.T, spaces string) {
			if !modetest.FolderModeHolds(t) {
				t.Skip("a folder's mode holds back nobody here")
			}
			dir := filepath.Join(spaces, "~alice")
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			if err := os.Chmod(dir, 0o400); err != nil {
				t.Fatal(err)
			}
		}, ".zone/spaces/~alice/shed can't be read ("},
		"no such folder": {func(t *testing.T, spaces string) {
			if err := os.RemoveAll(spaces); err != nil {
				t.Fatal(err)
			}
		}, "The spaces changed while the copy was made"},
	} {
		t.Run(name, func(t *testing.T) {
			data, to := transferSpacesWiki(t, nil), t.TempDir()
			transferSpacesWrite(t, data, map[string]string{people.SpaceFileName("~alice/shed"): "title = Shed\n", people.SpaceFileName("main"): "members = everyone\n"})
			r, _ := exportOptions([]string{"--output", filepath.Join(to, "w.tar.gz")}, io.Discard, io.Discard)
			wk := wiki.NewWiki()
			if err := r.openWiki(wk, transferSpacesEnv(data)); err != nil {
				t.Fatal(err)
			}
			tc.away(t, filepath.Join(data, people.StateDirName, people.SpaceFilesDir))
			err := r.archiveWiki(wk)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("the export: %v, %d spaces' files; want refused, saying %q", err, r.spaces, tc.want)
			}
			if left, err := os.ReadDir(to); err != nil || len(left) != 0 {
				t.Errorf("left where the archive goes: %v, %v", left, err)
			}
		})
	}
}

// A wiki of three repositories, exported and imported into a new
// folder, has each repository at its place with the same files and the
// same first commit, and its format file and its guard saying 4; and the
// title of alice's home, that alone of its file.
func TestImportThreeRepositoriesRoundTrip(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	transferSpacesWrite(t, data, map[string]string{people.SpaceFileName("~alice/home"): "title = Quillwort\nended = yes\n"})
	file := transferSpacesExport(t, data)
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, file, to); err != nil {
		t.Fatalf("import: %v", err)
	}
	for folder := range transferSpacesRepos {
		wantFirst, wantFiles := transferSpacesState(t, filepath.Join(data, filepath.FromSlash(folder)))
		first, files := transferSpacesState(t, filepath.Join(to, filepath.FromSlash(folder)))
		if first != wantFirst || files != wantFiles {
			t.Errorf("%s: first %q files %q, want %q %q", folder, first, files, wantFirst, wantFiles)
		}
	}
	if b, err := os.ReadFile(filepath.Join(to, people.SpaceFileName("~alice/home"))); err != nil || string(b) != "title = Quillwort\n" {
		t.Errorf("the title of alice's home: %q, %v", b, err)
	}
	if n, err := store.ReadFormatIn(to); err != nil || n != store.ReposFormat {
		t.Errorf("the imported wiki's format: %d %v", n, err)
	}
	if b, err := os.ReadFile(filepath.Join(to, store.OldFormatFileName)); err != nil || string(b) != "4\n" {
		t.Errorf("the imported wiki's guard: %q %v, want 4", b, err)
	}
	if _, err := os.Stat(filepath.Join(to, store.ImportDirName)); !os.IsNotExist(err) {
		t.Errorf("the stage is left: %v", err)
	}
}

// An imported format-4 wiki opens its stores: the import lists every
// repository the archive brought and the settings list on .zone/repos
// (RepoByImport), and none else, so the wiki taken as a start takes it
// has each space's store, a user's space's too.
func TestImportFormat4OpensItsStores(t *testing.T) {
	file := transferSpacesExport(t, transferSpacesWiki(t, nil))
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, file, to); err != nil {
		t.Fatalf("import: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(to, ".zone", store.ReposListName))
	for folder := range transferSpacesRepos {
		if line := folder + "\t" + store.RepoByImport + "\t"; err != nil || !strings.Contains(string(b), line) {
			t.Errorf(".zone/repos %q (%v), want the line of %s", b, err, folder)
		}
	}
	wk := wiki.NewWiki()
	r, _ := exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, io.Discard, io.Discard)
	if err := r.openWiki(wk, transferSpacesEnv(to)); err != nil {
		t.Fatalf("the imported wiki: %v", err)
	}
	repos, err := exportRepos(wk)
	if err != nil {
		t.Fatal(err)
	}
	var folders []string
	for _, repo := range repos {
		folders = append(folders, repo.folder)
	}
	if want := []string{"dev", "main", "~/alice/home"}; !slices.Equal(folders, want) {
		t.Errorf("the imported wiki's stores %q, want %q", folders, want)
	}
}

// The size an import may take (--max-size) counts the files of every
// repository: three that fit each but not together are refused, and
// nothing of the wiki is left in the folder.
func TestImportSizeCheckPerRepository(t *testing.T) {
	big := strings.Repeat("a", 100_000) // compressed to little in the archive, 100 kB checked out
	extra := map[string]map[string]string{}
	for folder := range transferSpacesRepos {
		extra[folder] = map[string]string{"big.md": big}
	}
	file := transferSpacesExport(t, transferSpacesWiki(t, extra))
	to := filepath.Join(t.TempDir(), "w")
	err := transferSpacesImport(t, file, to, "--max-size", "250KB")
	if err == nil || !strings.Contains(err.Error(), "--max-size") {
		t.Fatalf("an import of 300 kB under --max-size 250KB: %v", err)
	}
	if names := folderNames(t, to); len(names) != 0 {
		t.Errorf("the refused import left %q", names)
	}
}

// An import whose third repository can't be fetched (its branch has no
// commit) leaves no repository of the wiki behind, the first two
// fetched included: never a wiki of some of its spaces.
func TestImportStopLeavesNoHalfRepository(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	tree := t.TempDir()
	folders := []string{"dev", "main", "~/alice/home"}
	for _, folder := range folders {
		clone := filepath.Join(tree, filepath.FromSlash(folder))
		transferSpacesGit(t, tree, "clone", "-q", "--no-local", filepath.Join(data, filepath.FromSlash(folder)), clone)
	}
	config, err := os.ReadFile(filepath.Join(data, ".zone/config"))
	if err != nil {
		t.Fatal(err)
	}
	transferSpacesWrite(t, tree, map[string]string{"~/alice/home/.git/HEAD": "ref: refs/heads/gone\n", ".zone/config": string(config),
		people.SpaceFileName("dev"): "title = Dev\n"})
	var buf bytes.Buffer
	if err := wikiarchive.Write(&buf, tree, folders, store.ReposFormat, false); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "w.tar.gz")
	if err := os.WriteFile(file, buf.Bytes(), 0o666); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "w")
	err = transferSpacesImport(t, file, to)
	if err == nil || !strings.Contains(err.Error(), "~/alice/home: the archive's repository has no commit on its branch gone") {
		t.Fatalf("an import with a repository without commit: %v", err)
	}
	if names := folderNames(t, to); len(names) != 0 {
		t.Errorf("the failed import left %q", names)
	}
}

// An archive's repositories are taken at a wiki's places alone: the top
// by itself, or each at a store's (main, a space, ~/<user>/<space>).
// One beside the top's, or at a folder no store is kept in, is refused
// before anything is fetched: it would land where no store reads it.
func TestImportRefusesKeyOutsideStorePlace(t *testing.T) {
	for _, c := range []struct {
		repos []string
		want  string // "": taken
	}{
		{[]string{""}, ""},
		{[]string{"main", "dev", "~/alice/home"}, ""},
		{[]string{"main"}, ""},
		{[]string{"", "main"}, "its top is no place"},
		{[]string{"", "spaces/dev"}, "its top is no place"},
		{[]string{"main", "spaces/dev"}, "spaces/dev is no place"},
		{[]string{"main", "main/sub"}, "main/sub is no place"},
		{[]string{"~/alice"}, "~/alice is no place"},
		{[]string{"~"}, "~ is no place"},
		{[]string{"Main"}, "Main is no place"},
		{[]string{"~/alice/home/x"}, "~/alice/home/x is no place"},
	} {
		var names []string
		for _, folder := range c.repos {
			names = append(names, filepath.Join(folder, ".git/HEAD"), filepath.Join(folder, ".git/objects/ab/cd"))
		}
		var buf bytes.Buffer
		if err := wikiarchive.Write(&buf, transferReposTree(t, names...), c.repos, store.ReposFormat, false); err != nil {
			t.Fatal(err)
		}
		r := &importRun{unpacked: t.TempDir()}
		err := r.unpack(&buf)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%q refused: %v", c.repos, err)
		case c.want == "" && len(r.branches) != len(c.repos):
			t.Errorf("%q: branches %q", c.repos, r.branches)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%q: %v, want %q", c.repos, err, c.want)
		}
	}
}

// An archive's repository in a user's folder is taken only for a user
// its settings list, one of a made space only for a space whose file
// comes along: one of a user they don't (or of an archive without
// settings) would become the space of whoever is later made a user of
// that name, one of a space without its file the pages of the space made
// later of that name. Refused after the settings are read, before any
// fetch.
func TestImportRefusesRepositoryOfAUserNotListed(t *testing.T) {
	dev := spaceFiles{files: map[string]string{"dev": "title = Dev\n"}, private: map[string]string{"~alice/journal": "title = J\nended = yes\n"}}
	erased := spaceFiles{files: map[string]string{"dev": "ended = erased\n"}, erased: map[string]bool{"dev": true}}
	for _, c := range []struct {
		repos  []string
		users  []string
		spaces spaceFiles
		want   string // "": taken
	}{
		{[]string{"main", "dev", "~/alice/home", "~/alice/journal"}, []string{"alice"}, dev, ""},
		{[]string{""}, nil, spaceFiles{}, ""},
		{[]string{"main"}, nil, spaceFiles{}, ""},
		{[]string{"main", "~/bob/home"}, []string{"alice"}, dev, "~/bob/home is of the user bob, whom the archive's settings don't list"},
		{[]string{"main", "~/alice/home", "~/bob/notes"}, []string{"alice"}, dev, "~/bob/notes is of the user bob"},
		{[]string{"main", "~/alice/home"}, nil, dev, "~/alice/home is of the user alice"},
		{[]string{"main", "ops"}, []string{"alice"}, dev, "ops is of the space ops, whose file"},
		{[]string{"main", "dev"}, []string{"alice"}, spaceFiles{}, "dev is of the space dev, whose file"},
		{[]string{"main", "~/alice/plans"}, []string{"alice"}, dev, "~/alice/plans is of a private space whose file"},
		{[]string{"main"}, []string{"alice"}, erased, ""},
		{[]string{"main", "dev"}, []string{"alice"}, erased, "dev is of the space dev, whose file says it was deleted for good"},
		{[]string{""}, []string{"alice"}, spaceFiles{refused: []string{"x can't be read"}}, "x can't be read: whether the space is closed"},
	} {
		r := &importRun{found: wikiarchive.Found{Repos: c.repos}, users: c.users, spaces: c.spaces}
		err := r.checkRepoOwners()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%q with users %q refused: %v", c.repos, c.users, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%q with users %q: %v, want %q", c.repos, c.users, err, c.want)
		}
	}
}

// The stage is moved into place with its .zone (the format file in it)
// first: a move cut off leaves a folder an import run again takes by its
// format (TakeFolder), never repositories a space without it.
func TestImportMovesTheFormatFileFirst(t *testing.T) {
	dir := t.TempDir()
	transferSpacesWrite(t, dir, map[string]string{".gitignore": "", "dev/b.md": "", "main/a.md": "", store.FormatFileName: "4\n", store.OldFormatFileName: "4\n", ".zone/x": ""})
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := moveOrder(entries), []string{".zone", ".gitignore", store.OldFormatFileName, "dev", "main"}; !slices.Equal(got, want) {
		t.Errorf("moved in the order %q, want %q", got, want)
	}
}

// An import run again over a move a failure cut off (the stage, the
// format file and main's repository in place) starts over: the folder
// is taken by its format file, not refused as repositories a space
// without it.
func TestImportAgainOverAMoveCutOff(t *testing.T) {
	file := transferSpacesExport(t, transferSpacesWiki(t, nil))
	to := t.TempDir()
	transferSpacesWrite(t, to, map[string]string{store.ImportDirName + "/wiki/dev/b.md": "",
		store.ImportDirName + "/" + moveListName: `[".zone/format", ".zone/imported", "dev", "main"]`, store.FormatFileName: "4\n", ".zone/" + store.ImportedName: "", "main/home.md": ""})
	transferSpacesGit(t, filepath.Join(to, "main"), "init", "-q")
	if err := transferSpacesImport(t, file, to); err != nil {
		t.Fatalf("an import again over a move cut off: %v", err)
	}
	if names := folderNames(t, to); !slices.Equal(names, []string{".zone", store.OldFormatFileName, "dev", "main", "~"}) {
		t.Errorf("the folder holds %q", names)
	}
}
