package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// trackedIgnoredWiki: a repository with main/drafts/kept.md,
// main/drafts/sub/deep.md and main/a.md committed, ignore the .gitignore
// come since, and main/drafts/hidden.md on disk alone.
func trackedIgnoredWiki(t *testing.T, ignore string) (*Store, gitLandGit) {
	t.Helper()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{
		"main/a.md": "a\n", "main/drafts/kept.md": "kept\n", "main/drafts/sub/deep.md": "deep\n"})
	for rel, text := range map[string]string{".gitignore": ignore, "main/drafts/hidden.md": "hidden\n"} {
		if err := os.WriteFile(filepath.Join(st.root, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return st, gitLandGit{gitrepo.Repo{Dir: st.root}}
}

// trackedIgnoredLast: what the newest commit changed, as "A rel" lines.
func trackedIgnoredLast(t *testing.T, git gitLandGit) string {
	t.Helper()
	r := git.RunGit("show", "--format=", "--name-status", "--no-renames", "HEAD")
	if r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return strings.ReplaceAll(strings.TrimSpace(r.Stdout), "\t", " ")
}

// A file git tracks is committed as any other, whatever a .gitignore names,
// and one it ignores and doesn't track never is, in one landing with both.
func TestGitstoreATrackedFileInAnIgnoredFolderIsCommitted(t *testing.T) {
	t.Parallel()
	text := "new\n"
	put := func(rel string) storage.Write { return storage.Write{Rel: rel, Text: &text} }
	gone := func(rel string) storage.Write { return storage.Write{Rel: rel} }
	for name, c := range map[string]struct {
		ignore string
		writes []storage.Write
		want   string // the commit's, "" for none
	}{
		"both in one landing": {"drafts/\n",
			[]storage.Write{put("main/a.md"), put("main/b.md"), put("main/drafts/hidden.md"), put("main/drafts/kept.md"), put("main/drafts/new.md")},
			"M main/a.md\nA main/b.md\nM main/drafts/kept.md"},
		"alone":                 {"drafts/\n", []storage.Write{put("main/drafts/kept.md")}, "M main/drafts/kept.md"},
		"named itself":          {"*.md\n", []storage.Write{put("main/drafts/kept.md"), put("main/drafts/hidden.md")}, "M main/drafts/kept.md"},
		"everything ignored":    {"*\n", []storage.Write{put("main/a.md"), put("main/b.md")}, "M main/a.md"},
		"an ignored file alone": {"drafts/\n", []storage.Write{put("main/drafts/hidden.md")}, ""},
		"moved in":              {"drafts/\n", []storage.Write{gone("main/a.md"), put("main/drafts/a.md")}, "D main/a.md"},
		"moved out":             {"drafts/\n", []storage.Write{gone("main/drafts/kept.md"), put("main/kept.md")}, "D main/drafts/kept.md\nA main/kept.md"},
		"moved within":          {"drafts/\n", []storage.Write{gone("main/drafts/kept.md"), put("main/drafts/k.md")}, "D main/drafts/kept.md"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, git := trackedIgnoredWiki(t, c.ignore)
			d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: c.writes})
			if err != nil {
				t.Fatal(err)
			}
			if (d.Version != "") != (c.want != "") {
				t.Fatalf("landed %+v, want a commit: %v", d, c.want != "")
			}
			if c.want == "" {
				return
			}
			if got := trackedIgnoredLast(t, git); got != c.want {
				t.Errorf("the commit has %q, want %q", got, c.want)
			}
		})
	}
}

// A page made again after its deletion was committed is one git doesn't
// track, so ignored: uncommitted, and told so.
func TestGitstoreATrackedFileMadeAgainInAnIgnoredFolderIsIgnored(t *testing.T) {
	t.Parallel()
	st, git := trackedIgnoredWiki(t, "drafts/\n")
	const rel = "main/drafts/kept.md"
	ignored := func() bool {
		t.Helper()
		us, err := st.Unversioned(context.Background(), storage.UnversionedAsk{Rel: rel, Ignored: true})
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(us, func(u storage.Unversioned) bool { return u.How == storage.Ignored })
	}
	text := "again\n"
	for i, w := range []storage.Write{{Rel: rel, Text: &text}, {Rel: rel}, {Rel: rel, Text: &text}} {
		d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: []storage.Write{w}})
		if again := i == 2; err != nil || (d.Version == "") != again || ignored() != again {
			t.Errorf("write %d: %+v %v, ignored %v", i, d, err, ignored())
		}
	}
	if got := trackedIgnoredLast(t, git); got != "D "+rel {
		t.Errorf("the last commit has %q", got)
	}
}

// Files landed as they lie (Commit all, a start's commit): the tracked
// ones, no ignored one beside them, and none a person took out of git
// (git rm --cached) and git ignores.
func TestGitstoreFilesLandedAsTheyLieLeaveIgnoredOnesOut(t *testing.T) {
	t.Parallel()
	st, git := trackedIgnoredWiki(t, "drafts/\n")
	rels := []string{"main/drafts/kept.md", "main/drafts/hidden.md", "main/drafts/sub/deep.md"}
	for _, rel := range rels {
		if err := os.WriteFile(filepath.Join(st.root, rel), []byte("by hand\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := LandPaths(&st.opts, st.root, storage.Landing{Message: "All"}, rels); err != nil {
		t.Fatal(err)
	}
	if got := trackedIgnoredLast(t, git); got != "M main/drafts/kept.md\nM main/drafts/sub/deep.md" {
		t.Errorf("the commit has %q", got)
	}
	if r := git.RunGit("rm", "-q", "--cached", "main/drafts/kept.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	d, err := LandPaths(&st.opts, st.root, storage.Landing{Message: "All"}, rels[:1])
	if err != nil || d.Version != "" {
		t.Errorf("a file taken out of git: %+v %v, want no commit", d, err)
	}
}

// A git that fails at any step of the commit of a tracked file in an ignored
// folder is an error, never nothing to commit.
func TestGitstoreAGitFailingOverAnIgnoredFolderIsAnError(t *testing.T) {
	t.Parallel()
	for _, fails := range []string{"check-ignore", "ls-files", "add", "diff"} {
		t.Run(fails, func(t *testing.T) {
			t.Parallel()
			st, git := trackedIgnoredWiki(t, "drafts/\n")
			st.opts.Git = gitLandAltered{git, func(args []string, r gitrepo.Result) gitrepo.Result {
				if slices.Contains(args, fails) {
					return gitrepo.Result{Code: 128, Stderr: "fatal: no"}
				}
				return r
			}}
			text := "new\n"
			d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: "main/drafts/kept.md", Text: &text}}})
			if err == nil || !strings.Contains(err.Error(), "git "+fails) || d.Version != "" {
				t.Errorf("%+v, %v; want git %s's error", d, err, fails)
			}
		})
	}
}

// Ignored names the files, there or not, that no version would take, never a
// tracked one; a git that fails at any step is an error, never none ignored.
func TestGitstoreIgnoredIsWhatNoVersionTakes(t *testing.T) {
	t.Parallel()
	_, git := trackedIgnoredWiki(t, "drafts/\n")
	rels := []string{"main/a.md", "main/new.md", "main/drafts/kept.md", "main/drafts/hidden.md", "main/drafts/new.md"}
	for fails, is := range map[string]func(args []string) bool{
		"nothing":           func([]string) bool { return false },
		"what a rule names": func(args []string) bool { return slices.Contains(args, "--no-index") },
		"what git tracks":   func(args []string) bool { return slices.Contains(args, "ls-files") },
		"what is ignored of it": func(args []string) bool {
			return slices.Contains(args, "check-ignore") && !slices.Contains(args, "--no-index")
		},
	} {
		got, err := Ignored(gitLandAltered{git, func(args []string, r gitrepo.Result) gitrepo.Result {
			if is(args) {
				return gitrepo.Result{Code: 128, Stderr: "fatal: no"}
			}
			return r
		}}, "a move", rels)
		if fails != "nothing" {
			if err == nil {
				t.Errorf("git fails at %s: %q, no error", fails, got)
			}
		} else if err != nil || !slices.Equal(got, rels[3:]) {
			t.Errorf("%q, %v; want %q", got, err, rels[3:])
		}
	}
}

// A save of files no rule names asks git no more for the rule: one
// check-ignore, one add, the diff, the commit and its version.
func TestGitstoreAnOrdinarySaveRunsNoGitMoreForIgnoredFiles(t *testing.T) {
	t.Parallel()
	st, git := trackedIgnoredWiki(t, "drafts/\n")
	var ran []string
	st.opts.Git = gitLandAltered{git, func(args []string, r gitrepo.Result) gitrepo.Result {
		ran = append(ran, strings.TrimPrefix(strings.Join(args[:min(2, len(args))], " "), "--literal-pathspecs "))
		return r
	}}
	text := "new\n"
	if _, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: []storage.Write{
		{Rel: "main/a.md", Text: &text}, {Rel: "main/b.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"check-ignore -z", "add", "diff", "commit", "log -1"}; !slices.Equal(ran, want) {
		t.Errorf("git ran %q, want %q", ran, want)
	}
}

// A name at a space's top that git reads as pathspec magic is a
// name: asked of the rules as itself, never refused nor taken for another.
func TestGitstoreARuleIsAskedOfAMagicNameAsItself(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{":(glob)x.md", ":!x.md", ":(top)x.md", ":/x.md"} { // x.md is ignored
		st, git := trackedIgnoredWiki(t, "/x.md\n")
		file := filepath.Join(st.root, rel)
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte("new\n"), 0o644)); err != nil {
			t.Fatal(err)
		}
		d, err := LandPaths(&st.opts, st.root, storage.Landing{Message: "Save"}, []string{rel})
		if err != nil || d.Version == "" {
			t.Errorf("%s: %+v %v, want a commit", rel, d, err)
		} else if got := trackedIgnoredLast(t, git); got != "A "+rel {
			t.Errorf("%s: the commit has %q", rel, got)
		}
	}
}

// trackedIgnoredOwn: a repository of its own, with one commit, in st's folder
// main/name.
func trackedIgnoredOwn(t *testing.T, st *Store, name string) {
	t.Helper()
	dir := filepath.Join(st.root, "main", name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	own := gitLandGit{gitrepo.Repo{Dir: dir}}
	for _, r := range []gitrepo.Result{
		own.RunGit("init", "-q"),
		own.RunGit("-c", "user.name=z", "-c", "user.email=z@localhost", "commit", "-q", "--allow-empty", "-m", "first"),
	} {
		if r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
}

// A file in a submodule is git's error, also where a rule names its folder:
// no commit here takes it, and git status doesn't call it ignored.
func TestGitstoreAFileInAnIgnoredSubmoduleIsAnError(t *testing.T) {
	t.Parallel()
	st, git := trackedIgnoredWiki(t, "sub/\n")
	trackedIgnoredOwn(t, st, "sub")
	for _, r := range []gitrepo.Result{git.RunGit("add", "-f", "main/sub"), git.RunGit("commit", "-q", "-m", "sub")} {
		if r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	text := "new\n"
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: "main/sub/x.md", Text: &text}}})
	if err == nil || !strings.Contains(err.Error(), "in submodule") {
		t.Errorf("%+v %v, want git's error", d, err)
	}
}

// A save git add passes over and says nothing of is an error, written and not
// committed: of a file marked assume-unchanged, and of one in a repository of
// its own that git doesn't track. A marked file saved as it is committed is
// none, and neither is an unmarked one. Nothing beside it is committed either.
func TestGitstoreASaveGitPassesOverIsAnError(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		rel, text, mark, want, beside string // want: in the error, "" for none; beside: another file's text in the landing
	}{
		"marked":                  {"main/a.md", "new\n", "--assume-unchanged", "git was told not to look at main/a.md", "deep\n"},
		"marked, ignored too":     {"main/drafts/kept.md", "new\n", "--assume-unchanged", "git was told not to look at main/drafts/kept.md", "deep\n"},
		"marked, as committed":    {"main/a.md", "a\n", "--assume-unchanged", "", "deep\n"},
		"marked skip-worktree":    {"main/a.md", "new\n", "--skip-worktree", "git add", "deep\n"},
		"unmarked, as committed":  {"main/a.md", "a\n", "", "", "deep\n"},
		"in a repository":         {"main/own/x.md", "new\n", "", "git takes nothing of main/own/x.md", "deep\n"},
		"marked, another changed": {"main/a.md", "new\n", "--assume-unchanged", "git was told not to look at main/a.md", "deeper\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, git := trackedIgnoredWiki(t, "drafts/\n")
			trackedIgnoredOwn(t, st, "own")
			if c.mark != "" {
				if r := git.RunGit("update-index", c.mark, c.rel); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
			}
			d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: c.rel, Text: &c.text}, {Rel: "main/drafts/sub/deep.md", Text: &c.beside}}})
			if d.Version != "" || (err != nil) != (c.want != "") {
				t.Fatalf("%+v %v, want no commit and an error: %v", d, err, c.want != "")
			}
			if err != nil && (!errors.Is(err, storage.ErrNotCommitted) || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("%v, want it not committed: %s", err, c.want)
			}
		})
	}
}

// A marked file is never taken away, as no commit would say so and the text
// saved since the mark is in no version: a landing that removes or moves it is
// refused, nothing written; a write that may fail does so alone. One a hand
// took away is an error to commit.
func TestGitstoreAMarkedFileIsNotTakenAway(t *testing.T) {
	t.Parallel()
	const rel, text = "main/a.md", "in no version\n"
	for _, mark := range []string{"--assume-unchanged", "--skip-worktree"} {
		for name, writes := range map[string][]storage.Write{
			"deleted":  {{Rel: rel}},
			"moved":    {{Rel: "main/z.md", From: rel}},
			"may fail": {{Rel: "main/z.md", From: rel, MayFail: true}, {Rel: "main/drafts/kept.md", Text: storagetest.Text("more\n")}},
		} {
			t.Run(name+mark, func(t *testing.T) {
				t.Parallel()
				st, git := trackedIgnoredWiki(t, "")
				if r := git.RunGit("update-index", mark, rel); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
				at := filepath.Join(st.root, rel)
				if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Take", Writes: writes})
				if name == "may fail" {
					if err != nil || len(d.Failed) != 1 || !trackedIgnoredMarked(d.Failed[0].Err, rel) || d.Version == "" || !slices.Equal(d.Changed, []string{"main/drafts/kept.md"}) {
						t.Errorf("%+v %v, want the move failed alone", d, err)
					}
				} else if !trackedIgnoredMarked(err, rel) || len(d.Written) != 0 {
					t.Errorf("%+v %v, want it refused, nothing written", d, err)
				}
				if got, err := os.ReadFile(at); string(got) != text {
					t.Errorf("it holds %q %v, want its text", got, err)
				}
				if _, err := os.Lstat(filepath.Join(st.root, "main/z.md")); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("the new place: %v, want nothing there", err)
				}
				if err := os.Remove(at); err != nil {
					t.Fatal(err)
				}
				if d, err := LandPaths(&st.opts, st.root, storage.Landing{Message: "All"}, []string{rel}); err == nil || d.Version != "" {
					t.Errorf("taken away by hand: %+v %v, want an error", d, err)
				}
			})
		}
	}
}

// trackedIgnoredMarked: err is the refusal of a write as rel is marked.
func trackedIgnoredMarked(err error, rel string) bool {
	marked := (*storage.MarkedError)(nil)
	return errors.As(err, &marked) && marked.Rel == rel && !errors.Is(err, storage.ErrNotCommitted)
}

// An undo or a restore (Landing.Restores) goes over no marked file that is
// there, whatever it holds, as no commit would take what is written:
// refused, nothing written, as where git can't say. One that is gone is
// written, and an ordinary save goes on, in place and not committed.
func TestGitstoreAMarkedFileIsNotRestoredOver(t *testing.T) {
	t.Parallel()
	const rel, unsaved = "main/a.md", "in no version\n"
	for name, c := range map[string]struct {
		now     string // what the file holds; "": gone
		save    bool   // an ordinary save
		fails   string // the git command that fails
		refused bool
		unnamed bool // the refusal is git's error
	}{
		"changed":                      {now: unsaved, refused: true},
		"as in git":                    {now: "a\n", refused: true},
		"gone":                         {},
		"changed, saved":               {now: unsaved, save: true},
		"git can't say what is marked": {now: unsaved, fails: "ls-files", refused: true, unnamed: true},
	} {
		for _, mark := range []string{"--assume-unchanged", "--skip-worktree"} {
			t.Run(name+mark, func(t *testing.T) {
				t.Parallel()
				st, git := trackedIgnoredWiki(t, "")
				if r := git.RunGit("update-index", mark, rel); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
				at := filepath.Join(st.root, rel)
				if err := os.Remove(at); err != nil {
					t.Fatal(err)
				}
				if c.now != "" {
					if err := os.WriteFile(at, []byte(c.now), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				opts := st.opts
				opts.Git = gitLandAltered{git, func(args []string, r gitrepo.Result) gitrepo.Result {
					if c.fails != "" && slices.Contains(args, c.fails) {
						r.Code = 128
					}
					return r
				}}
				d, err := st.With(opts).Land(context.Background(), storage.Landing{User: "alice", Message: "Undo", Restores: !c.save,
					Writes: []storage.Write{{Rel: "main/z.md", Text: storagetest.Text("z\n")}, {Rel: rel, Text: storagetest.Text("older\n")}}})
				want := "older\n"
				if c.refused {
					want = c.now
					if err == nil || errors.Is(err, storage.ErrNotCommitted) || trackedIgnoredMarked(err, rel) == c.unnamed || len(d.Written) != 0 {
						t.Errorf("%+v %v, want it refused, nothing written", d, err)
					}
				} else if !errors.Is(err, storage.ErrNotCommitted) || len(d.Written) != 2 {
					t.Errorf("%+v %v, want it written, not committed", d, err)
				}
				if got, err := os.ReadFile(at); string(got) != want {
					t.Errorf("it holds %q %v, want %q", got, err, want)
				}
				if _, err := os.Lstat(filepath.Join(st.root, "main/z.md")); (err != nil) != c.refused {
					t.Errorf("the other file: %v", err)
				}
			})
		}
	}
}

// Nor over a file there that git holds nothing of, one ignored or in a git
// repository of its own; one it tracks in an ignored folder is written and
// committed, as is one that isn't there.
func TestGitstoreAnUntrackedFileIsNotRestoredOver(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		rel     string
		refused bool
	}{
		"ignored":                     {"main/drafts/hidden.md", true},
		"in a repository of its own":  {"main/own/n.md", true},
		"tracked, its folder ignored": {"main/drafts/kept.md", false},
		"not there":                   {"main/new.md", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, _ := trackedIgnoredWiki(t, "drafts/\n")
			own := filepath.Join(st.root, "main/own")
			if err := os.Mkdir(own, 0o755); err != nil {
				t.Fatal(err)
			}
			if r := (gitLandGit{gitrepo.Repo{Dir: own}}).RunGit("init", "-q"); r.Code != 0 {
				t.Fatal(r.Stderr)
			}
			if err := os.WriteFile(filepath.Join(own, "n.md"), []byte("own\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			was, _ := os.ReadFile(filepath.Join(st.root, c.rel))
			d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Undo", Restores: true,
				Writes: []storage.Write{{Rel: "main/z.md", Text: storagetest.Text("z\n")}, {Rel: c.rel, Text: storagetest.Text("older\n")}}})
			got, _ := os.ReadFile(filepath.Join(st.root, c.rel))
			if !c.refused {
				if err != nil || string(got) != "older\n" || !slices.Contains(d.Changed, c.rel) {
					t.Errorf("%+v %v, it holds %q; want it written and committed", d, err, got)
				}
				return
			}
			if marked := (*storage.MarkedError)(nil); !trackedIgnoredMarked(err, c.rel) || !errors.As(err, &marked) || !marked.Untracked || len(d.Written) != 0 || string(got) != string(was) {
				t.Errorf("%+v %v, it holds %q; want it refused as untracked, nothing written", d, err, got)
			}
			if _, err := os.Lstat(filepath.Join(st.root, "main/z.md")); err == nil {
				t.Error("the other file is written")
			}
		})
	}
	// One that can't be looked at is refused with the disk's error, not taken
	// as not there (asked of restoresOver itself: looks after it refuse too).
	st, _ := trackedIgnoredWiki(t, "")
	if err := os.Symlink("loop", filepath.Join(st.root, "main/loop")); err != nil {
		t.Fatal(err)
	}
	p := &landPlan{s: st, l: storage.Landing{Message: "Undo", Restores: true, Writes: []storage.Write{{Rel: "main/loop/n.md", Text: storagetest.Text("older\n")}}}}
	if err := p.restoresOver(); !errors.Is(err, syscall.ELOOP) {
		t.Errorf("a file that can't be looked at: %v, want the disk's error", err)
	}
	// One made by hand since the restore was read is told as changed, to be
	// read again, not as one git keeps nothing of.
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Undo", Restores: true, Expect: []storage.Expect{{Rel: "main/drafts/hidden.md"}},
		Writes: []storage.Write{{Rel: "main/drafts/hidden.md", Text: storagetest.Text("older\n")}}})
	if marked := (*storage.MarkedError)(nil); !errors.Is(err, storage.ErrChanged) || errors.As(err, &marked) || len(d.Written) != 0 {
		t.Errorf("a file made meanwhile: %+v %v, want it told as changed, nothing written", d, err)
	}
	if got, err := os.ReadFile(filepath.Join(st.root, "main/drafts/hidden.md")); string(got) != "hidden\n" {
		t.Errorf("a file made meanwhile holds %q %v", got, err)
	}
}

// Marked names the files asked of alone: not a marked one in a folder where a
// file asked of would be.
func TestGitstoreMarkedNamesOnlyTheFilesAskedOf(t *testing.T) {
	t.Parallel()
	_, git := trackedIgnoredWiki(t, "")
	for _, rel := range []string{"main/a.md", "main/drafts/kept.md"} {
		if r := git.RunGit("update-index", "--assume-unchanged", rel); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	if got, err := Marked(git, "ask", []string{"main/a.md", "main/drafts"}); err != nil || !slices.Equal(got, []string{"main/a.md"}) {
		t.Errorf("%q %v, want main/a.md alone", got, err)
	}
}
