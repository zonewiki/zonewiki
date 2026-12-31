package spacerepo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/gitrepo"
	"zonewiki/internal/pagedisk"
)

// usersIn: the repository at dir.
func usersIn(dir string) Repo { return Repo{Repo: gitrepo.Repo{Dir: dir}} }

// usersRepo: the folder of a space's repository whose second commit is
// author's ("": Zonewiki's own, so no user's).
func usersRepo(t *testing.T, author string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "main")
	if _, err := MakeSpaceRepo(dir, "main", 1700000000, makeRepoRun(dir)); err != nil {
		t.Fatal(err)
	}
	usersCommit(t, dir, author)
	return dir
}

// usersCommit: a commit by author in the repository at dir.
func usersCommit(t *testing.T, dir, author string) {
	t.Helper()
	args := []string{"-c", "user.name=Zonewiki", "-c", "user.email=zonewiki@localhost", "commit", "-q", "--allow-empty", "-m", "Second"}
	if author != "" {
		args = append(args, "--author="+author)
	}
	makeRepoGit(t, dir, args...)
}

// usersPacks: the packs' folder of the repository at dir.
func usersPacks(dir string) string { return filepath.Join(dir, ".git", "objects", "pack") }

// usersLonePack: the history of the repository at dir repacked into one
// pack without its index, under its own name or (temp) as a repack names
// one before its rename; the pack's path without .pack.
func usersLonePack(t *testing.T, dir string, temp bool) string {
	t.Helper()
	makeRepoGit(t, dir, "repack", "-adq")
	idx, _ := filepath.Glob(filepath.Join(usersPacks(dir), "*.idx"))
	if len(idx) != 1 {
		t.Fatalf("packs: %v", idx)
	}
	stem := strings.TrimSuffix(idx[0], ".idx")
	err := errors.Join(os.Remove(idx[0]), os.Chmod(stem+".pack", 0o644))
	if temp {
		was := stem
		stem = filepath.Join(usersPacks(dir), ".tmp-1-"+filepath.Base(stem))
		err = errors.Join(err, os.Rename(was+".pack", stem+".pack"))
	}
	if err != nil {
		t.Fatal(err)
	}
	return stem
}

// usersCutPack: the pack cut in half.
func usersCutPack(t *testing.T, pack string) {
	t.Helper()
	info, err := os.Stat(pack)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(pack, info.Size()/2); err != nil {
		t.Fatal(err)
	}
}

// usersGit: from here to the test's end a git that runs the shell words
// then where word is among its arguments, and is the real one otherwise.
func usersGit(t *testing.T, word, then string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \" $* \" in *\" " + word + " \"*) " + then + ";; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// usersGitFails: what a failing git does (usersGit).
const usersGitFails = "echo 'fatal: failing on purpose' >&2; exit 128"

// usersPacksAsked: the repository made one that names another folder for
// its objects (a linked worktree's commondir), so that git is asked where
// its packs are, and does then (usersGit).
func usersPacksAsked(then string) func(t *testing.T, dir string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, ".git", "commondir"), []byte(".\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		usersGit(t, "--git-path", then)
	}
}

// A user's commit is found on a branch and where no ref reaches it, one
// of a leaf's too; a history of Zonewiki's own commits, and a folder
// without a history, name no one.
func TestUserInHistoryNamesAUser(t *testing.T) {
	t.Parallel()
	if user, err := usersIn(filepath.Join(t.TempDir(), "main")).UserInHistory(true); user != "" || err != nil {
		t.Errorf("no history: %q, %v", user, err)
	}
	for author, want := range map[string]string{"": "", "maria <maria@zone>": "maria", "maria <maria@leaf>": "maria"} {
		dir := usersRepo(t, author)
		if user, err := usersIn(dir).UserInHistory(true); user != want || err != nil {
			t.Errorf("%q on the branch: %q, %v", author, user, err)
		}
		makeRepoGit(t, dir, "update-ref", "HEAD", "HEAD~1")
		if user, err := usersIn(dir).UserInHistory(true); user != want || err != nil {
			t.Errorf("%q where no ref reaches it: %q, %v", author, user, err)
		}
	}
}

// A history that can't be read, whole or in part, is an error, never one
// without users: read so, a wiki with users would be opened as a new one
// to whoever comes. Nothing is mended on the way: a pack without its
// index stays without.
func TestUserInHistoryRefusesWhatItCantRead(t *testing.T) {
	lone := func(t *testing.T, dir string) { usersLonePack(t, dir, false) }
	git := func(word, then string) func(*testing.T, string) {
		return func(t *testing.T, _ string) { usersGit(t, word, then) }
	}
	for name, spoil := range map[string]func(t *testing.T, dir string){
		"the objects' folder not told":    usersPacksAsked(usersGitFails),
		"the branches not read":           git("--all", usersGitFails),
		"the objects not listed":          git("cat-file", usersGitFails),
		"an object passed over in a word": git("cat-file", "echo 'error: index file is too small' >&2; exit 0"),
		"the objects' commits not read":   git("--no-walk=unsorted", usersGitFails),
		"a lone pack":                     lone,
		"a repack's lone pack":            func(t *testing.T, dir string) { usersLonePack(t, dir, true) },
		"a lone pack cut short":           func(t *testing.T, dir string) { usersCutPack(t, usersLonePack(t, dir, false)+".pack") },
		"no branch, a repack's cut pack, then a lone one": func(t *testing.T, dir string) {
			usersLonePack(t, dir, false) // read after .tmp-*, which is passed over
			branch := strings.TrimSpace(makeRepoGit(t, dir, "symbolic-ref", "HEAD"))
			makeRepoGit(t, dir, "update-ref", "-d", branch) // else git misses its commit, and says so
			if err := os.WriteFile(filepath.Join(usersPacks(dir), ".tmp-1-pack-a.pack"), []byte("PACK"), 0o444); err != nil {
				t.Fatal(err)
			}
		},
		"a .git that names nothing": func(t *testing.T, dir string) {
			if err := os.Rename(filepath.Join(dir, ".git"), filepath.Join(dir, "gone")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(dir, "away"), filepath.Join(dir, ".git")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := usersRepo(t, "")
			spoil(t, dir)
			if user, err := usersIn(dir).UserInHistory(true); err == nil || user != "" {
				t.Errorf("%q, %v; want an error", user, err)
			}
			if idx, _ := filepath.Glob(filepath.Join(usersPacks(dir), "*.idx")); len(idx) != 0 {
				t.Errorf("an index written: %v", idx)
			}
		})
	}
	if user, err := usersIn(usersRepo(t, "")).UserInHistory(false); err == nil || user != "" || !strings.Contains(err.Error(), "install git") {
		t.Errorf("no git to read it: %q, %v; want an error", user, err)
	}
}

// A whole pack without its index is indexed again from itself, under its
// own name or a repack's, beside a loose copy a power cut emptied, also
// where git is asked for the packs' folder (a commondir); the commit is read
// from it then.
func TestMendPackIndexIndexesAWholePack(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ temp, asked bool }{{false, false}, {true, false}, {false, true}} {
		dir := usersRepo(t, "maria <maria@zone>")
		head := makeRepoGit(t, dir, "rev-parse", "HEAD")
		stem := usersLonePack(t, dir, c.temp)
		if c.asked {
			if err := os.WriteFile(filepath.Join(dir, ".git", "commondir"), []byte(".\n"), 0o666); err != nil {
				t.Fatal(err)
			}
		}
		loose := filepath.Join(dir, ".git", "objects", head[:2], head[2:])
		if err := errors.Join(os.MkdirAll(filepath.Dir(loose), 0o777), os.WriteFile(loose, nil, 0o444)); err != nil {
			t.Fatal(err)
		}
		if err := usersIn(dir).MendPackIndex(); err != nil || !pagedisk.Exists(stem+".idx") {
			t.Fatalf("%+v: %v, or no index", c, err)
		}
		makeRepoGit(t, dir, "cat-file", "commit", head)
	}
}

// A pack that can't be indexed gets no index, so lost data never looks
// whole: the start is refused, but for a repack's own pack cut short,
// which is passed over and stays where it is.
func TestMendPackIndexRefusesWhatItCantIndex(t *testing.T) {
	lone := func(word, then string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			usersLonePack(t, dir, false)
			usersGit(t, word, then)
		}
	}
	link := func(to string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			if err := os.Symlink(to, filepath.Join(usersPacks(dir), ".tmp-1-pack-a.pack")); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, c := range map[string]struct {
		spoil func(t *testing.T, dir string)
		says  string // "": passed over
	}{
		"cut short":             {func(t *testing.T, dir string) { usersCutPack(t, usersLonePack(t, dir, false)+".pack") }, "restore the repository from a backup"},
		"a repack's, cut":       {func(t *testing.T, dir string) { usersCutPack(t, usersLonePack(t, dir, true)+".pack") }, ""},
		"no objects' folder":    {usersPacksAsked(usersGitFails), "can't find the wiki's objects"},
		"no packs' folder told": {usersPacksAsked("exit 0"), "can't find the wiki's objects"},
		"a .git emptied": {func(t *testing.T, dir string) {
			if err := errors.Join(os.RemoveAll(filepath.Join(dir, ".git")), os.Mkdir(filepath.Join(dir, ".git"), 0o777)); err != nil {
				t.Fatal(err)
			}
		}, "can't find the wiki's objects"},
		"a packs' folder that is none": {func(t *testing.T, dir string) {
			if err := errors.Join(os.RemoveAll(usersPacks(dir)), os.WriteFile(usersPacks(dir), nil, 0o666)); err != nil {
				t.Fatal(err)
			}
		}, "can't be read"},
		"the checksum's kind not said": {lone("--show-object-format", usersGitFails), "whether it is whole can't be told"},
		"a checksum not known":         {lone("--show-object-format", "echo sha3; exit 0"), "whether it is whole can't be told"},
		"a pack that names nothing":    {link("gone"), "whether it is whole can't be told"},
		"a pack that is no file":       {link(os.DevNull), "whether it is whole can't be told"},
		"git doesn't index it":         {lone("index-pack", usersGitFails), "which is whole, but git couldn't index it again (fatal: failing on purpose)"},
		"git ends without a word":      {lone("index-pack", "exit 3"), "git ended with code 3"},
		"git leaves no index behind":   {lone("index-pack", "exit 0"), "couldn't index it again"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := usersRepo(t, "maria <maria@zone>")
			c.spoil(t, dir)
			packs, _ := filepath.Glob(filepath.Join(usersPacks(dir), "*.pack"))
			err := usersIn(dir).MendPackIndex()
			if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
				t.Errorf("%v; want %q", err, c.says)
			}
			if idx, _ := filepath.Glob(filepath.Join(usersPacks(dir), "*.idx")); len(idx) != 0 {
				t.Errorf("an index given: %v", idx)
			}
			if left, _ := filepath.Glob(filepath.Join(usersPacks(dir), "*.pack")); len(left) != len(packs) {
				t.Errorf("packs %v, were %v", left, packs)
			}
		})
	}
}

// packCut goes by the checksum of the repository's object format, SHA-1's
// or SHA-256's; a pack shorter than one is cut short, and one that can't
// be read (here: a folder) is an error, never cut short.
func TestPackCutGoesByThePacksChecksum(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"sha1", "sha256"} {
		dir := t.TempDir()
		makeRepoGit(t, dir, "init", "-q", "--object-format="+format)
		usersCommit(t, dir, "alice <alice@zone>")
		pack := usersLonePack(t, dir, false) + ".pack"
		r := usersIn(dir)
		git, err := HistoryGit(r.Dir)
		if err != nil {
			t.Fatal(err)
		}
		is := func(what string, want bool) {
			t.Helper()
			if cut, err := r.packCut(git, pack); err != nil || cut != want {
				t.Errorf("%s, %s: cut short %v, %v", format, what, cut, err)
			}
		}
		is("whole", false)
		usersCutPack(t, pack)
		is("half", true)
		if err := os.Truncate(pack, 10); err != nil {
			t.Fatal(err)
		}
		is("10 bytes", true)
		if cut, err := r.packCut(git, filepath.Dir(pack)); err == nil || cut {
			t.Errorf("%s, a folder: cut short %v, %v", format, cut, err)
		}
	}
}
