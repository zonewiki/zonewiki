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
	root := t.TempDir()
	f := adoptFolder{root: root, dir: filepath.Join(root, "dev")}
	f.write(t, ".git/HEAD", "ref: refs/heads/main\n")
	f.write(t, ".git/refs/heads/main", adoptCommit+"\n")
	f.write(t, ".git/objects/pack/pack-1.pack", "pack")
	f.write(t, ".git/config", "[core]\n\thooksPath = /tmp/nowhere\n")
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

// adoptSeam: v replaced by to for the test.
func adoptSeam[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// adoptPermsHold: skips the test where a file's mode doesn't hold for
// who runs it (root with CAP_DAC_OVERRIDE): no unreadable or unwritable
// path can be made there. ./run.sh's go test drops the capability.
func adoptPermsHold(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	shut := filepath.Join(dir, "shut")
	if err := os.WriteFile(shut, nil, 0); err != nil {
		t.Fatal(err)
	}
	_, err := os.ReadFile(shut)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0o700) }()
	if err == nil || canWrite(dir) == nil {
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
	link := func(rel string) step { return func(t *testing.T, f adoptFolder) { f.symlink(t, "page.md", rel) } }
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
		{"not writable", "folder", func(t *testing.T, f adoptFolder) {
			adoptPermsHold(t)
			f.chmod(t, ".", 0o500)
		},
			func(t *testing.T, f adoptFolder) { f.chmod(t, ".", 0o700) }},
		{"another user's", "owner", seam(func(t *testing.T) { adoptSeam(t, &euid, func() int { return os.Geteuid() + 1 }) }),
			seam(func(t *testing.T) { adoptSeam(t, &euid, os.Geteuid) })},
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
		{"another namespace", "head", put(".git/HEAD", "ref: refs/remotes/origin/main\n"), put(".git/HEAD", "ref: refs/heads/main\n")},
		{"branch no commit", "head", del(".git/refs/heads/main"), put(".git/refs/heads/main", adoptCommit+"\n")},
		{"symbolic branch", "head", put(".git/refs/heads/main", "ref: refs/heads/other\n"), put(".git/refs/heads/main", adoptCommit+"\n")},
		{"merge", "busy", put(".git/MERGE_HEAD", adoptCommit), del(".git/MERGE_HEAD")},
		{"cherry-pick", "busy", put(".git/CHERRY_PICK_HEAD", adoptCommit), del(".git/CHERRY_PICK_HEAD")},
		{"revert", "busy", put(".git/REVERT_HEAD", adoptCommit), del(".git/REVERT_HEAD")},
		{"bisect", "busy", put(".git/BISECT_LOG", "x"), del(".git/BISECT_LOG")},
		{"rebase-merge", "busy", dir(".git/rebase-merge"), del(".git/rebase-merge")},
		{"rebase-apply", "busy", dir(".git/rebase-apply"), del(".git/rebase-apply")},
		{"index.lock", "busy", put(".git/index.lock", ""), del(".git/index.lock")},
		{"alternates", "alternates", put(".git/objects/info/alternates", "/elsewhere/objects\n"), put(".git/objects/info/alternates", "\n")},
		{"http-alternates", "alternates", put(".git/objects/info/http-alternates", "https://x/\n"), del(".git/objects/info/http-alternates")},
		{"replace ref", "replace", put(".git/refs/replace/"+adoptCommit, adoptCommit), del(".git/refs/replace/" + adoptCommit)},
		{"packed replace", "replace", put(".git/packed-refs", adoptCommit+" refs/replace/"+adoptCommit+"\n"), del(".git/packed-refs")},
		{"grafts", "grafts", put(".git/info/grafts", adoptCommit), del(".git/info/grafts")},
		{"shallow", "grafts", put(".git/shallow", adoptCommit), del(".git/shallow")},
		{"promisor", "grafts", put(".git/objects/pack/pack-1.promisor", ""), del(".git/objects/pack/pack-1.promisor")},
		{"nested folder", "nested", put("notes/sub/.git/HEAD", "ref: refs/heads/main\n"), del("notes/sub/.git")},
		{"nested file", "nested", put("notes/.git", "gitdir: ../x\n"), del("notes/.git")},
		{"nested any case", "nested", dir("notes/.GIT"), del("notes/.GIT")},
		{"gitmodules", "submodules", put(".gitmodules", "[submodule \"x\"]\n"), del(".gitmodules")},
		{"symlink", "special", link("notes/link.md"), del("notes/link.md")},
		{"objects a symlink", "alternates gitdir", func(t *testing.T, f adoptFolder) {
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
		{"tasks", "tree", dir("_tasks"), del("_tasks")},
		{"tasks any case", "tree", dir("_TASKS"), del("_TASKS")},
		{"zone", "tree", dir(".zone"), del(".zone")},
		{"zone any case", "tree", dir(".Zone"), del(".Zone")},
		{"format file", "tree", put(".zone-format", "4\n"), del(".zone-format")},
		{"format file any case", "tree", put(".Zone-Format", "4\n"), del(".Zone-Format")},
		{"no room", "disk", seam(func(t *testing.T) { adoptSeam(t, &freeBytes, func(string) (uint64, error) { return 10, nil }) }),
			seam(func(t *testing.T) { adoptSeam(t, &freeBytes, func(string) (uint64, error) { return 1 << 40, nil }) })},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdoptFolder(t)
			if _, refused := Check(f.root, f.dir); refused != nil {
				t.Fatalf("the folder as made is refused: %v", refused)
			}
			tc.brk(t, f)
			_, refused := Check(f.root, f.dir)
			if words := adoptWords(refused); !slices.Equal(words, strings.Fields(tc.word)) {
				t.Fatalf("refused %v, want %s alone:\n%v", words, tc.word, refused)
			}
			tc.mend(t, f)
			found, refused := Check(f.root, f.dir)
			if refused != nil {
				t.Fatalf("still refused once mended: %v", refused)
			}
			if found.Branch != "main" || found.Head != adoptCommit || found.GitBytes == 0 || found.TreeBytes == 0 {
				t.Errorf("found %+v", found)
			}
		})
	}
}

// TestAdoptUnreadableRefuses: a path Check can't read refuses (F3), never
// reads as "nothing there": a .git subfolder, a file the walk can't
// stat, a packed-refs the branch's commit is in.
// TestAdoptCheckSizes: Check sums the bytes of .git's regular files and
// of the tree's apart, for the disk row and the stage's size: the
// folder's one walk is the one way adopt sizes a folder.
func TestAdoptCheckSizes(t *testing.T) {
	f := newAdoptFolder(t)
	found, refused := Check(f.root, f.dir)
	wantGit := int64(len("ref: refs/heads/main\n") + len(adoptCommit+"\n") + len("pack") + len("[core]\n\thooksPath = /tmp/nowhere\n"))
	wantTree := int64(len("# A page\n") + len("more\n"))
	if refused != nil || found.GitBytes != wantGit || found.TreeBytes != wantTree {
		t.Errorf("Check = %+v, %v; want GitBytes %d, TreeBytes %d", found, refused, wantGit, wantTree)
	}
}

func TestAdoptUnreadableRefuses(t *testing.T) {
	adoptPermsHold(t)
	cases := []struct {
		name  string
		words []string
		brk   func(t *testing.T, f adoptFolder)
	}{
		{".git subfolder", []string{"grafts", "owner"}, func(t *testing.T, f adoptFolder) { f.chmod(t, ".git/objects/pack", 0) }},
		{"refs folder", []string{"head", "owner", "replace"}, func(t *testing.T, f adoptFolder) { f.chmod(t, ".git/refs", 0) }},
		{"file not stat'ed", []string{"owner"}, func(t *testing.T, f adoptFolder) { f.chmod(t, "notes", 0o400) }},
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
			found, refused := Check(f.root, f.dir)
			if words := adoptWords(refused); !slices.Equal(words, tc.words) {
				t.Fatalf("refused %v, want %v:\n%v", words, tc.words, refused)
			}
			if !strings.Contains(refused.Error(), "can't read") || found != (Found{}) {
				t.Errorf("refusal doesn't say what it can't read, or found %+v:\n%v", found, refused)
			}
		})
	}
}

// TestAdoptHeadStillReadsPackedRefs: the branch's commit is read from
// packed-refs where its file isn't there, and HeadStill sees the branch
// moved, HEAD on another branch, or the commit gone.
func TestAdoptHeadStillReadsPackedRefs(t *testing.T) {
	f := newAdoptFolder(t)
	f.remove(t, ".git/refs/heads/main")
	f.write(t, ".git/packed-refs", "# pack-refs with: peeled fully-peeled sorted\n"+
		strings.Repeat("1", 40)+" refs/heads/mainline\n"+adoptCommit+" refs/heads/main\n^"+strings.Repeat("2", 40)+"\n")
	found, refused := Check(f.root, f.dir)
	if refused != nil || found.Head != adoptCommit || found.Branch != "main" {
		t.Fatalf("found %+v, refused %v", found, refused)
	}
	if err := HeadStill(f.dir, "main", adoptCommit); err != nil {
		t.Fatalf("HeadStill: %v", err)
	}
	moved := strings.Repeat("3", 40)
	for name, change := range map[string]func(){
		"moved in packed-refs": func() { f.write(t, ".git/packed-refs", moved+" refs/heads/main\n") },
		"moved by a loose ref": func() { f.write(t, ".git/refs/heads/main", moved+"\n") },
		"another branch":       func() { f.write(t, ".git/HEAD", "ref: refs/heads/mainline\n") },
		"gone":                 func() { f.remove(t, ".git/packed-refs") },
	} {
		t.Run(name, func(t *testing.T) {
			f.write(t, ".git/HEAD", "ref: refs/heads/main\n")
			f.write(t, ".git/packed-refs", adoptCommit+" refs/heads/main\n"+strings.Repeat("1", 40)+" refs/heads/mainline\n")
			f.remove(t, ".git/refs/heads/main")
			change()
			var r reformat.Refusal
			if err := HeadStill(f.dir, "main", adoptCommit); !errors.As(err, &r) || r.Word != "head" {
				t.Errorf("HeadStill = %v, want a head refusal", err)
			}
		})
	}
}

// TestAdoptReasonsCollected: every reason a folder is refused is said
// together, a line each, and a row names at most shownMax paths.
func TestAdoptReasonsCollected(t *testing.T) {
	f := newAdoptFolder(t)
	f.write(t, ".gitmodules", "")
	f.write(t, ".git/MERGE_HEAD", adoptCommit)
	f.mkdir(t, "_tasks")
	for i := range shownMax + 5 {
		f.symlink(t, "page.md", "link"+string(rune('a'+i))+".md")
	}
	_, refused := Check(f.root, f.dir)
	if words := adoptWords(refused); !slices.Equal(words, []string{"busy", "special", "submodules", "tree"}) {
		t.Fatalf("refused %v:\n%v", words, refused)
	}
	if lines := strings.Count(refused.Error(), "\n") + 1; lines != len(refused) || len(refused) != 4 {
		t.Errorf("%d lines for %d reasons:\n%v", lines, len(refused), refused)
	}
	if !strings.Contains(refused.Error(), "and 5 more") {
		t.Errorf("the symlinks aren't cut at %d:\n%v", shownMax, refused)
	}
}

// TestAdoptUnsupportedSystemRefuses: where the system can't say the free
// room, the mount or whether Zonewiki may write (ErrUnsupported), the
// row refuses (F3).
func TestAdoptUnsupportedSystemRefuses(t *testing.T) {
	unsupportedErr := func(t *testing.T, word string, set func()) {
		set()
		f := newAdoptFolder(t)
		_, refused := Check(f.root, f.dir)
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
	t.Run("writable", func(t *testing.T) {
		unsupportedErr(t, "folder", func() { adoptSeam(t, &canWrite, func(string) error { return errors.ErrUnsupported }) })
	})
}

// TestAdoptHeadStillReadsNoLink: HeadStill reads HEAD and the branch's
// ref only as files of a .git folder: a .git, HEAD, ref or folder of
// refs swapped for a symlink to a repository with the same ids refuses.
func TestAdoptHeadStillReadsNoLink(t *testing.T) {
	for name, swap := range map[string]func(t *testing.T, f adoptFolder){
		".git": func(t *testing.T, f adoptFolder) {
			f.rename(t, ".git", "real.git")
			f.symlink(t, "real.git", ".git")
		},
		"HEAD": func(t *testing.T, f adoptFolder) {
			f.rename(t, ".git/HEAD", "HEAD")
			f.symlink(t, "../HEAD", ".git/HEAD")
		},
		"ref": func(t *testing.T, f adoptFolder) {
			f.rename(t, ".git/refs/heads/main", "main")
			f.symlink(t, "../../../main", ".git/refs/heads/main")
		},
		"refs folder": func(t *testing.T, f adoptFolder) {
			f.rename(t, ".git/refs", "refs")
			f.symlink(t, "../refs", ".git/refs")
		},
		"packed-refs": func(t *testing.T, f adoptFolder) {
			f.remove(t, ".git/refs/heads/main")
			f.write(t, "packed", adoptCommit+" refs/heads/main\n")
			f.symlink(t, "../packed", ".git/packed-refs")
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAdoptFolder(t)
			if err := HeadStill(f.dir, "main", adoptCommit); err != nil {
				t.Fatalf("HeadStill before the swap: %v", err)
			}
			swap(t, f)
			var r reformat.Refusal
			if err := HeadStill(f.dir, "main", adoptCommit); !errors.As(err, &r) || r.Word != "head" {
				t.Errorf("HeadStill = %v, want a head refusal", err)
			}
		})
	}
}

// TestAdoptSystemErrorsRefuse: an answer of the system that is an error
// (not ErrUnsupported) refuses the row with what it couldn't read, and a
// folder or .git that can't be Lstat'ed refuses.
func TestAdoptSystemErrorsRefuse(t *testing.T) {
	boom := errors.New("boom")
	for name, set := range map[string]func(t *testing.T){
		"mount":    func(t *testing.T) { adoptSeam(t, &sameMount, func(string, string) (bool, error) { return true, boom }) },
		"writable": func(t *testing.T) { adoptSeam(t, &canWrite, func(string) error { return boom }) },
	} {
		t.Run(name, func(t *testing.T) {
			set(t)
			f := newAdoptFolder(t)
			_, refused := Check(f.root, f.dir)
			if words := adoptWords(refused); !slices.Equal(words, []string{"folder"}) || !strings.Contains(refused.Error(), "can't read") {
				t.Errorf("refused %v", refused)
			}
		})
	}
	t.Run("folder unreadable", func(t *testing.T) {
		adoptPermsHold(t)
		f := newAdoptFolder(t)
		f.chmod(t, "..", 0)
		_, refused := Check(f.root, f.dir)
		if words := adoptWords(refused); !slices.Equal(words, []string{"folder"}) || !strings.Contains(refused.Error(), "can't read") {
			t.Errorf("refused %v", refused)
		}
	})
	t.Run(".git unreadable", func(t *testing.T) {
		adoptPermsHold(t)
		f := newAdoptFolder(t)
		f.chmod(t, ".", 0o600)
		_, refused := Check(f.root, f.dir)
		if !slices.Contains(adoptWords(refused), "gitdir") || !strings.Contains(refused.Error(), "can't read .git") {
			t.Errorf("refused %v", refused)
		}
	})
}
