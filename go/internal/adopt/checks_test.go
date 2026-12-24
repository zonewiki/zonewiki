package adopt

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/reformat"
)

// adoptCommit: the commit id the test folders' branch says.
const adoptCommit = "0123456789abcdef0123456789abcdef01234567"

// adoptFolder: a test wiki's folder (root) and a folder in it (dir) laid
// out as a repository git made, without git: HEAD on main, main's ref, an
// object folder, a page.
type adoptFolder struct{ root, dir string }

func newAdoptFolder(t *testing.T) adoptFolder {
	t.Helper()
	base := t.TempDir()
	f := adoptFolder{root: filepath.Join(base, "wiki"), dir: filepath.Join(base, "dev")}
	if err := os.MkdirAll(filepath.Join(f.root, ".zone", "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.write(t, ".git/HEAD", "ref: refs/heads/main\n")
	f.write(t, ".git/refs/heads/main", adoptCommit+"\n")
	f.write(t, ".git/objects/pack/pack-1.pack", "pack")
	f.write(t, ".git/config", "[core]\n\tbare = false\n")
	f.write(t, "page.md", "# A page\n")
	f.write(t, "notes/more.md", "more\n")
	return f
}

func (f adoptFolder) path(rel string) string { return filepath.Join(f.dir, filepath.FromSlash(rel)) }

func (f adoptFolder) write(t *testing.T, rel, text string) {
	t.Helper()
	p := f.path(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f adoptFolder) mkdir(t *testing.T, rel string) {
	t.Helper()
	if err := os.MkdirAll(f.path(rel), 0o700); err != nil {
		t.Fatal(err)
	}
}

func (f adoptFolder) remove(t *testing.T, rel string) {
	t.Helper()
	if err := os.RemoveAll(f.path(rel)); err != nil {
		t.Fatal(err)
	}
}

func (f adoptFolder) rename(t *testing.T, from, to string) {
	t.Helper()
	if err := os.Rename(f.path(from), f.path(to)); err != nil {
		t.Fatal(err)
	}
}

func (f adoptFolder) symlink(t *testing.T, target, rel string) {
	t.Helper()
	if err := os.Symlink(target, f.path(rel)); err != nil {
		t.Fatal(err)
	}
}

func (f adoptFolder) chmod(t *testing.T, rel string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(f.path(rel), mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(f.path(rel), 0o700) })
}

// found: what Check would give of f, its .git open, without the checks.
func (f adoptFolder) found(t *testing.T) Found {
	t.Helper()
	git, err := os.OpenRoot(f.path(".git"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { git.Close() })
	return Found{Branch: "main", Head: adoptCommit, git: git}
}

// adoptSeam: v replaced by to for the test.
func adoptSeam[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// adoptPermsHold: skips the test where a file's mode doesn't hold for
// who runs it (root with CAP_DAC_OVERRIDE): no unreadable path can be
// made there. ./run.sh's go test drops the capability.
func adoptPermsHold(t *testing.T) {
	t.Helper()
	shut := filepath.Join(t.TempDir(), "shut")
	if err := os.WriteFile(shut, nil, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(shut); err == nil {
		t.Skip("a file's mode doesn't hold for who runs the test (root with CAP_DAC_OVERRIDE)")
	}
}

// adoptWords: the words of refused, A-Z, once each.
func adoptWords(refused reformat.Refused) []string {
	var words []string
	for _, r := range refused {
		words = append(words, r.Word)
	}
	slices.Sort(words)
	return slices.Compact(words)
}

// TestAdoptFolderRefusals: each row of design-8 4.1 that reads files
// refuses a folder with its word alone (a symlinked HEAD or ref: gitdir
// by the walk, head by the read), and passes once mended.
func TestAdoptFolderRefusals(t *testing.T) {
	type step func(t *testing.T, f adoptFolder)
	put := func(rel, text string) step { return func(t *testing.T, f adoptFolder) { f.write(t, rel, text) } }
	dir := func(rel string) step { return func(t *testing.T, f adoptFolder) { f.mkdir(t, rel) } }
	del := func(rel string) step { return func(t *testing.T, f adoptFolder) { f.remove(t, rel) } }
	moved := func(from, to string) (step, step) {
		return func(t *testing.T, f adoptFolder) { f.rename(t, from, to) }, func(t *testing.T, f adoptFolder) { f.rename(t, to, from) }
	}
	seam := func(set func(t *testing.T)) step { return func(t *testing.T, _ adoptFolder) { set(t) } }
	noGitBrk, noGitMend := moved(".git", ".git-away")
	// onBranch: HEAD on name, whose ref holds the commit: refused by the
	// name alone (a name git's check-ref-format refuses).
	onBranch := func(name string) (step, step) {
		return func(t *testing.T, f adoptFolder) {
				f.write(t, ".git/refs/heads/"+name, adoptCommit+"\n")
				f.write(t, ".git/HEAD", "ref: refs/heads/"+name+"\n")
			}, func(t *testing.T, f adoptFolder) {
				f.remove(t, ".git/refs/heads/"+name)
				f.write(t, ".git/HEAD", "ref: refs/heads/main\n")
			}
	}
	dotsBrk, dotsMend := onBranch("a..b")
	endDotBrk, endDotMend := onBranch("main.")
	tabBrk, tabMend := onBranch("ma\tin")
	tildeBrk, tildeMend := onBranch("ma~in")
	spaceBrk, spaceMend := onBranch("main ")
	crBrk, crMend := onBranch("main\r")
	climbBrk, climbMend := onBranch("../config")
	cases := []struct {
		name, word string // word: the words refused, A-Z, space-separated
		brk, mend  step
	}{
		{"no folder", "folder", func(t *testing.T, f adoptFolder) { _ = os.Rename(f.dir, f.dir+"-away") },
			func(t *testing.T, f adoptFolder) { _ = os.Rename(f.dir+"-away", f.dir) }},
		{"folder a symlink", "folder", func(t *testing.T, f adoptFolder) {
			_ = os.Rename(f.dir, f.dir+"-real")
			_ = os.Symlink(f.dir+"-real", f.dir)
		}, func(t *testing.T, f adoptFolder) {
			_ = os.Remove(f.dir)
			_ = os.Rename(f.dir+"-real", f.dir)
		}},
		{"folder a file", "folder", func(t *testing.T, f adoptFolder) {
			_ = os.Rename(f.dir, f.dir+"-real")
			_ = os.WriteFile(f.dir, nil, 0o600)
		}, func(t *testing.T, f adoptFolder) {
			_ = os.Remove(f.dir)
			_ = os.Rename(f.dir+"-real", f.dir)
		}},
		{"another mount", "folder", seam(func(t *testing.T) {
			adoptSeam(t, &sameMount, func(string, string) (bool, error) { return false, nil })
		}), seam(func(t *testing.T) { adoptSeam(t, &sameMount, func(string, string) (bool, error) { return true, nil }) })},
		{"no .git", "gitdir", noGitBrk, noGitMend},
		{".git a file", "gitdir", func(t *testing.T, f adoptFolder) {
			f.rename(t, ".git", "real.git")
			f.write(t, ".git", "gitdir: real.git\n")
		}, func(t *testing.T, f adoptFolder) {
			f.remove(t, ".git")
			f.rename(t, "real.git", ".git")
		}},
		{".git a symlink", "gitdir", func(t *testing.T, f adoptFolder) {
			f.rename(t, ".git", "real.git")
			f.symlink(t, "real.git", ".git")
		}, func(t *testing.T, f adoptFolder) {
			f.remove(t, ".git")
			f.rename(t, "real.git", ".git")
		}},
		{"commondir", "gitdir", put(".git/commondir", ".."), del(".git/commondir")},
		{"worktrees", "gitdir", dir(".git/worktrees/other"), del(".git/worktrees/other")},
		{"reftable", "gitdir", dir(".git/reftable"), del(".git/reftable")},
		{"detached", "head", put(".git/HEAD", adoptCommit+"\n"), put(".git/HEAD", "ref: refs/heads/main\n")},
		{"branch with ..", "head", dotsBrk, dotsMend},
		{"branch ending in .", "head", endDotBrk, endDotMend},
		{"branch with a tab", "head", tabBrk, tabMend},
		{"branch with ~", "head", tildeBrk, tildeMend},
		{"branch ending in a space", "head", spaceBrk, spaceMend},
		{"HEAD with CRLF", "head", crBrk, crMend},
		{"branch climbing out", "head", climbBrk, climbMend},
		{"no HEAD", "head", del(".git/HEAD"), put(".git/HEAD", "ref: refs/heads/main\n")},
		{"another namespace", "head", put(".git/HEAD", "ref: refs/remotes/origin/main\n"), put(".git/HEAD", "ref: refs/heads/main\n")},
		{"branch no commit", "head", del(".git/refs/heads/main"), put(".git/refs/heads/main", adoptCommit+"\n")},
		{"symbolic branch", "head", put(".git/refs/heads/main", "ref: refs/heads/other\n"), put(".git/refs/heads/main", adoptCommit+"\n")},
		{"alternates", "alternates", put(".git/objects/info/alternates", "/elsewhere/objects\n"), put(".git/objects/info/alternates", "\n")},
		{"http-alternates", "alternates", put(".git/objects/info/http-alternates", "https://x/\n"), del(".git/objects/info/http-alternates")},
		{"replace ref", "replace", put(".git/refs/replace/"+adoptCommit, adoptCommit), del(".git/refs/replace/" + adoptCommit)},
		{"packed replace", "replace", put(".git/packed-refs", adoptCommit+" refs/replace/"+adoptCommit+"\n"), del(".git/packed-refs")},
		{"grafts", "grafts", put(".git/info/grafts", adoptCommit), del(".git/info/grafts")},
		{"shallow", "grafts", put(".git/shallow", adoptCommit), del(".git/shallow")},
		{"promisor", "grafts", put(".git/objects/pack/pack-1.promisor", ""), del(".git/objects/pack/pack-1.promisor")},
		{"objects a symlink", "alternates gitdir grafts", func(t *testing.T, f adoptFolder) {
			f.rename(t, ".git/objects", "elsewhere-objects")
			f.symlink(t, "../elsewhere-objects", ".git/objects")
		}, func(t *testing.T, f adoptFolder) {
			f.remove(t, ".git/objects")
			f.rename(t, "elsewhere-objects", ".git/objects")
		}},
		{"ref file a symlink", "gitdir head", func(t *testing.T, f adoptFolder) {
			f.rename(t, ".git/refs/heads/main", "elsewhere-ref")
			f.symlink(t, "../../../elsewhere-ref", ".git/refs/heads/main")
		}, func(t *testing.T, f adoptFolder) {
			f.remove(t, ".git/refs/heads/main")
			f.rename(t, "elsewhere-ref", ".git/refs/heads/main")
		}},
		{"HEAD a symlink", "gitdir head", func(t *testing.T, f adoptFolder) {
			f.rename(t, ".git/HEAD", "elsewhere-HEAD")
			f.symlink(t, "../elsewhere-HEAD", ".git/HEAD")
		}, func(t *testing.T, f adoptFolder) {
			f.remove(t, ".git/HEAD")
			f.rename(t, "elsewhere-HEAD", ".git/HEAD")
		}},
		{"refs folder a symlink", "gitdir head replace", func(t *testing.T, f adoptFolder) {
			f.rename(t, ".git/refs", "elsewhere-refs")
			f.symlink(t, "../elsewhere-refs", ".git/refs")
		}, func(t *testing.T, f adoptFolder) {
			f.remove(t, ".git/refs")
			f.rename(t, "elsewhere-refs", ".git/refs")
		}},
		{"packed-refs a symlink", "gitdir head replace", func(t *testing.T, f adoptFolder) {
			f.remove(t, ".git/refs/heads/main")
			f.write(t, "elsewhere-packed", adoptCommit+" refs/heads/main\n")
			f.symlink(t, "../elsewhere-packed", ".git/packed-refs")
		}, func(t *testing.T, f adoptFolder) {
			f.remove(t, ".git/packed-refs")
			f.write(t, ".git/refs/heads/main", adoptCommit+"\n")
		}},
		{"no room", "disk", seam(func(t *testing.T) { adoptSeam(t, &freeBytes, func(string) (uint64, error) { return 10, nil }) }),
			seam(func(t *testing.T) { adoptSeam(t, &freeBytes, func(string) (uint64, error) { return 1 << 40, nil }) })},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdoptFolder(t)
			if _, refused := Check(f.root, "dev", f.dir); refused != nil {
				t.Fatalf("the folder as made is refused: %v", refused)
			}
			tc.brk(t, f)
			_, refused := Check(f.root, "dev", f.dir)
			if words := adoptWords(refused); !slices.Equal(words, strings.Fields(tc.word)) {
				t.Fatalf("refused %v, want %s alone:\n%v", words, tc.word, refused)
			}
			tc.mend(t, f)
			found, refused := Check(f.root, "dev", f.dir)
			if refused != nil {
				t.Fatalf("still refused once mended: %v", refused)
			}
			if found.Branch != "main" || found.Head != adoptCommit || found.ObjectBytes == 0 {
				t.Errorf("found %+v", found)
			}
		})
	}
}

// TestAdoptCheckSizes: Check sums the bytes of the source's objects, and
// the stage is asked three times that: the copy, the fetched history and
// the head's files.
func TestAdoptCheckSizes(t *testing.T) {
	f := newAdoptFolder(t)
	want := int64(len("pack"))
	for free, refuses := range map[uint64]bool{uint64(3*want) - 1: true, uint64(3 * want): false} {
		adoptSeam(t, &freeBytes, func(string) (uint64, error) { return free, nil })
		found, refused := Check(f.root, "dev", f.dir)
		if (refused != nil) != refuses || !refuses && found.ObjectBytes != want {
			t.Errorf("%d bytes free: %+v, %v; want ObjectBytes %d, refused %v", free, found, refused, want, refuses)
		}
	}
}

// TestAdoptSourceTakenAsItLies: what is no matter of the branch's commits
// refuses nothing: a merge or rebase going on, a git running there, files,
// links, repositories and Zonewiki's own names beside .git, a folder that
// can't be written in.
func TestAdoptSourceTakenAsItLies(t *testing.T) {
	f := newAdoptFolder(t)
	for _, rel := range []string{".git/MERGE_HEAD", ".git/rebase-merge/x", ".git/index.lock", "notes/sub/.git/HEAD", ".gitmodules", "_tasks/x", ".zone/x"} {
		f.write(t, rel, "x")
	}
	f.symlink(t, "nowhere", "link.md")
	f.chmod(t, ".", 0o500)
	if _, refused := Check(f.root, "dev", f.dir); refused != nil {
		t.Errorf("refused: %v", refused)
	}
}

// TestAdoptSourceOutsideTheWiki: a source in the wiki's folder, at the
// space's place or below .zone, reached by a link on the way, or around the
// wiki is refused as folder; one beside it, also by a like name, isn't.
func TestAdoptSourceOutsideTheWiki(t *testing.T) {
	for name, c := range map[string]struct {
		at   string // from the wiki's parent folder
		by   string // the path given, where another
		want string
	}{
		"its place":     {at: "wiki/dev", want: "lies in the wiki's folder: move it out first"},
		"below .zone":   {at: "wiki/.zone/tmp/x", want: "lies in the wiki's folder: move it out first"},
		"by a link":     {at: "wiki/dev", by: "way/dev", want: "lies in the wiki's folder: move it out first"},
		"beside it":     {at: "wiki-old"},
		"a link beside": {at: "other/dev", by: "elsewhere/dev"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAdoptFolder(t)
			base := filepath.Dir(f.root)
			to := filepath.Join(base, filepath.FromSlash(c.at))
			err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o700), os.Rename(f.dir, to), os.Symlink("wiki", filepath.Join(base, "way")),
				os.Symlink("other", filepath.Join(base, "elsewhere")))
			if err != nil {
				t.Fatal(err)
			}
			given := to
			if c.by != "" {
				given = filepath.Join(base, filepath.FromSlash(c.by))
			}
			_, refused := Check(f.root, "ops", given)
			if c.want == "" && refused != nil || c.want != "" && (len(refused) != 1 || refused[0].Word != "folder" || !strings.Contains(refused[0].Text, c.want)) {
				t.Errorf("refused %v, want %q", refused, c.want)
			}
		})
	}
	f := newAdoptFolder(t)
	in := filepath.Join(f.dir, "wiki")
	if err := os.Rename(f.root, in); err != nil {
		t.Fatal(err)
	}
	if _, refused := Check(in, "ops", f.dir); len(refused) != 1 || !strings.Contains(refused.Error(), "the wiki's folder lies in") {
		t.Errorf("a source around the wiki: %v", refused)
	}
}

// TestAdoptOutsideNotToldRefuses: where it can't be told whether the source
// lies in the wiki's folder (which can't be opened), Check refuses it.
func TestAdoptOutsideNotToldRefuses(t *testing.T) {
	f := newAdoptFolder(t)
	adoptSeam(t, &sameMount, func(string, string) (bool, error) { return true, nil })
	adoptSeam(t, &freeBytes, func(string) (uint64, error) { return 1 << 40, nil })
	_, refused := Check(f.root+"-gone", "dev", f.dir)
	if len(refused) != 1 || refused[0].Word != "folder" || !strings.Contains(refused[0].Text, "can't be told") {
		t.Errorf("refused %v, want folder alone: it can't be told", refused)
	}
}

// TestAdoptSourceSwappedAsItIsOpened: a source swapped for a link to a
// folder that would pass, between the look at its path and its opening, is
// refused, as a link there is.
func TestAdoptSourceSwappedAsItIsOpened(t *testing.T) {
	f, other := newAdoptFolder(t), newAdoptFolder(t)
	adoptSeam(t, &openRoot, func(dir string) (*os.Root, error) {
		if err := errors.Join(os.Rename(f.dir, f.dir+"-was"), os.Symlink(other.dir, f.dir)); err != nil {
			t.Fatal(err)
		}
		return os.OpenRoot(dir)
	})
	if _, refused := Check(f.root, "dev", f.dir); len(refused) != 1 || refused[0].Word != "folder" || !strings.Contains(refused[0].Text, "was swapped") {
		t.Errorf("refused %v, want folder alone: it was swapped", refused)
	}
}

// TestAdoptOutsideAskedOfTheOpenedFolder: a source in the wiki's folder,
// reached by a link on its way that names a folder outside once it is
// opened, is still refused: where it lies is asked of what was opened.
func TestAdoptOutsideAskedOfTheOpenedFolder(t *testing.T) {
	f := newAdoptFolder(t)
	base := filepath.Dir(f.root)
	way := filepath.Join(base, "way")
	if err := errors.Join(os.Mkdir(filepath.Join(base, "out"), 0o700), os.Rename(f.dir, filepath.Join(f.root, "dev")), os.Symlink("wiki", way),
		os.CopyFS(filepath.Join(base, "out", "dev"), os.DirFS(filepath.Join(f.root, "dev")))); err != nil {
		t.Fatal(err)
	}
	adoptSeam(t, &openRoot, func(dir string) (*os.Root, error) {
		r, err := os.OpenRoot(dir)
		return r, errors.Join(err, os.Remove(way), os.Symlink("out", way))
	})
	if _, refused := Check(f.root, "ops", filepath.Join(way, "dev")); len(refused) != 1 || !strings.Contains(refused[0].Text, "lies in the wiki's folder") {
		t.Errorf("refused %v, want it to lie in the wiki's folder", refused)
	}
}

// TestAdoptMountAskedOfTheRename: the mount row holds the wiki's temp
// folder against the nearest folder there is on the way to the space's
// place, whose rename needs one mount; the source may lie on another.
func TestAdoptMountAskedOfTheRename(t *testing.T) {
	f := newAdoptFolder(t)
	if err := os.MkdirAll(filepath.Join(f.root, "~", "alice"), 0o700); err != nil {
		t.Fatal(err)
	}
	for place, want := range map[string]string{"dev": "", "~/alice/journal": "~/alice", "~/bob/home": "~"} {
		var asked []string
		adoptSeam(t, &sameMount, func(a, b string) (bool, error) { asked = append(asked, a, b); return true, nil })
		_, refused := Check(f.root, place, f.dir)
		if refused != nil || !slices.Equal(asked, []string{filepath.Join(f.root, ".zone", "tmp"), filepath.Join(f.root, want)}) {
			t.Errorf("%s: asked %v, refused %v", place, asked, refused)
		}
	}
}

func TestAdoptUnreadableRefuses(t *testing.T) {
	adoptPermsHold(t)
	cases := []struct {
		name  string
		words []string
		brk   func(t *testing.T, f adoptFolder)
	}{
		{".git subfolder", []string{"gitdir", "grafts"}, func(t *testing.T, f adoptFolder) { f.chmod(t, ".git/objects/pack", 0) }},
		{"refs folder", []string{"gitdir", "head", "replace"}, func(t *testing.T, f adoptFolder) { f.chmod(t, ".git/refs", 0) }},
		{"file not stat'ed", []string{"gitdir"}, func(t *testing.T, f adoptFolder) { f.write(t, ".git/logs/HEAD", "x"); f.chmod(t, ".git/logs", 0o400) }},
		{"packed-refs", []string{"head", "replace"}, func(t *testing.T, f adoptFolder) {
			f.remove(t, ".git/refs/heads/main")
			f.write(t, ".git/packed-refs", adoptCommit+" refs/heads/main\n")
			f.chmod(t, ".git/packed-refs", 0)
		}},
		{"HEAD", []string{"head"}, func(t *testing.T, f adoptFolder) { f.chmod(t, ".git/HEAD", 0) }},
		{"alternates", []string{"alternates"}, func(t *testing.T, f adoptFolder) {
			f.write(t, ".git/objects/info/alternates", "")
			f.chmod(t, ".git/objects/info/alternates", 0)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdoptFolder(t)
			tc.brk(t, f)
			found, refused := Check(f.root, "dev", f.dir)
			if words := adoptWords(refused); !slices.Equal(words, tc.words) {
				t.Fatalf("refused %v, want %v:\n%v", words, tc.words, refused)
			}
			if !strings.Contains(refused.Error(), "can't read") || found != (Found{}) {
				t.Errorf("refusal doesn't say what it can't read, or found %+v:\n%v", found, refused)
			}
		})
	}
}

// TestAdoptCheckReadsPackedRefs: the branch's commit is read from
// packed-refs where its file isn't there, its own line alone (not a longer
// name's, nor a tag's peeled one), and from its file where both say one; in
// neither, the head row refuses.
func TestAdoptCheckReadsPackedRefs(t *testing.T) {
	ones, twos := strings.Repeat("1", 40), strings.Repeat("2", 40)
	for name, c := range map[string]struct{ head, loose, branch, want string }{
		"packed":         {"main", "", "main", adoptCommit},
		"another branch": {"mainline", "", "mainline", ones},
		"a file too":     {"main", twos, "main", twos},
		"gone":           {"away", "", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAdoptFolder(t)
			f.remove(t, ".git/refs/heads/main")
			f.write(t, ".git/packed-refs", "# pack-refs with: peeled fully-peeled sorted\n"+
				ones+" refs/heads/mainline\n"+adoptCommit+" refs/heads/main\n^"+twos+"\n")
			f.write(t, ".git/HEAD", "ref: refs/heads/"+c.head+"\n")
			if c.loose != "" {
				f.write(t, ".git/refs/heads/main", c.loose+"\n")
			}
			found, refused := Check(f.root, "dev", f.dir)
			if found.Branch != c.branch || found.Head != c.want {
				t.Errorf("found %+v, want %s at %q", found, c.branch, c.want)
			}
			if words := adoptWords(refused); (c.want == "") != slices.Equal(words, []string{"head"}) || c.want != "" && refused != nil {
				t.Errorf("refused %v", refused)
			}
		})
	}
}

// TestAdoptReasonsCollected: every reason a source is refused is said
// together, a line each, and a row names at most shownMax paths.
func TestAdoptReasonsCollected(t *testing.T) {
	f := newAdoptFolder(t)
	f.write(t, ".git/shallow", adoptCommit)
	f.write(t, ".git/HEAD", adoptCommit+"\n")
	for i := range shownMax + 5 {
		f.symlink(t, "HEAD", ".git/link"+string(rune('a'+i)))
	}
	_, refused := Check(f.root, "dev", f.dir)
	if words := adoptWords(refused); !slices.Equal(words, []string{"gitdir", "grafts", "head"}) {
		t.Fatalf("refused %v:\n%v", words, refused)
	}
	if lines := strings.Count(refused.Error(), "\n") + 1; lines != len(refused) || len(refused) != 3 {
		t.Errorf("%d lines for %d reasons:\n%v", lines, len(refused), refused)
	}
	if !strings.Contains(refused.Error(), "and 5 more") {
		t.Errorf("the links aren't cut at %d:\n%v", shownMax, refused)
	}
}

// TestAdoptUnsupportedSystemRefuses: where the system can't say the free
// room or the mount (ErrUnsupported), the row refuses (F3).
func TestAdoptUnsupportedSystemRefuses(t *testing.T) {
	unsupportedErr := func(t *testing.T, word string, set func()) {
		set()
		f := newAdoptFolder(t)
		_, refused := Check(f.root, "dev", f.dir)
		if len(refused) != 1 || refused[0] != (reformat.Refusal{Word: word, Text: unsupported}) {
			t.Errorf("refused %v, want %s: %s alone", refused, word, unsupported)
		}
	}
	t.Run("free room", func(t *testing.T) {
		unsupportedErr(t, "disk", func() {
			adoptSeam(t, &freeBytes, func(string) (uint64, error) { return 0, errors.ErrUnsupported })
		})
	})
	t.Run("mount", func(t *testing.T) {
		unsupportedErr(t, "folder", func() {
			adoptSeam(t, &sameMount, func(string, string) (bool, error) { return false, errors.ErrUnsupported })
		})
	})
}

// TestAdoptSystemErrorsRefuse: an answer of the system that is an error
// (not ErrUnsupported) refuses the row with what it couldn't read, and a
// folder or .git that can't be Lstat'ed refuses.
func TestAdoptSystemErrorsRefuse(t *testing.T) {
	boom := errors.New("boom")
	for name, set := range map[string]func(t *testing.T){
		"mount": func(t *testing.T) { adoptSeam(t, &sameMount, func(string, string) (bool, error) { return true, boom }) },
	} {
		t.Run(name, func(t *testing.T) {
			set(t)
			f := newAdoptFolder(t)
			_, refused := Check(f.root, "dev", f.dir)
			if words := adoptWords(refused); !slices.Equal(words, []string{"folder"}) || !strings.Contains(refused.Error(), "can't read") {
				t.Errorf("refused %v", refused)
			}
		})
	}
	t.Run("folder unreadable", func(t *testing.T) {
		adoptPermsHold(t)
		f := newAdoptFolder(t)
		f.chmod(t, "..", 0)
		_, refused := Check(f.root, "dev", f.dir)
		if words := adoptWords(refused); !slices.Equal(words, []string{"folder"}) || !strings.Contains(refused.Error(), "can't read") {
			t.Errorf("refused %v", refused)
		}
	})
	t.Run(".git unreadable", func(t *testing.T) {
		adoptPermsHold(t)
		f := newAdoptFolder(t)
		f.chmod(t, ".git", 0)
		_, refused := Check(f.root, "dev", f.dir)
		if !slices.Contains(adoptWords(refused), "gitdir") || !strings.Contains(refused.Error(), "can't read .git") {
			t.Errorf("refused %v", refused)
		}
	})
}
