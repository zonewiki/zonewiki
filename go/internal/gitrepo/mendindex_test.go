package gitrepo

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mendIndexRepo: a repository with the pages edited, gone and kept
// committed, made with git init's options init; and its index file.
func mendIndexRepo(t *testing.T, init ...string) (r Repo, index string) {
	t.Helper()
	r = repo(t)
	if len(init) > 0 {
		r.Dir = t.TempDir()
		must(t, r, Call{}, append([]string{"init", "-q"}, init...)...)
	}
	r.Env = []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.org", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.org"}
	for _, rel := range []string{"edited.md", "gone.md", "kept.md"} {
		mendIndexWrite(t, filepath.Join(r.Dir, rel), []byte("# "+rel+"\n"))
	}
	must(t, r, Call{}, "add", ".")
	must(t, r, Call{}, "commit", "-q", "-m", "pages")
	return r, filepath.Join(r.Dir, ".git", "index")
}

// mendIndexNext commits a new file next.md by its name, as a save does.
func mendIndexNext(t *testing.T, r Repo) {
	t.Helper()
	mendIndexWrite(t, filepath.Join(r.Dir, "next.md"), []byte("# next\n"))
	must(t, r, Call{}, "add", "--", "next.md")
	must(t, r, Call{}, "commit", "-q", "-m", "next", "--", "next.md")
	if got := must(t, r, Call{}, "show", "--name-status", "--format=", "HEAD"); got != "A\tnext.md\n" {
		t.Errorf("the next commit holds %q", got)
	}
}

// mendIndexRead: the file's bytes; nil where none is there.
func mendIndexRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return b
}

func mendIndexWrite(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o666); err != nil {
		t.Fatal(err)
	}
}

// A damaged, truncated, empty or missing index is built anew: what was
// changed by hand and not committed is on disk as it was and uncommitted,
// the damaged file is kept, and the next save's commit holds it alone.
func TestMendIndexBuildsADamagedOneAnew(t *testing.T) {
	for name, damage := range map[string]func([]byte) []byte{
		"empty":             func([]byte) []byte { return []byte{} },
		"cut in its header": func(b []byte) []byte { return b[:7] },
		"cut in an entry":   func(b []byte) []byte { return b[:len(b)/2] },
		"its end cut":       func(b []byte) []byte { return b[:len(b)-1] },
		"all zeros":         func(b []byte) []byte { return make([]byte, len(b)) },
		"zeros at its end":  func(b []byte) []byte { return append(b[:len(b)/2:len(b)/2], make([]byte, len(b)/2)...) },
		"a byte changed":    func(b []byte) []byte { b[40] ^= 0xff; return b },
		"missing":           nil,
	} {
		t.Run(name, func(t *testing.T) {
			r, index := mendIndexRepo(t)
			at := func(rel string) string { return filepath.Join(r.Dir, rel) }
			mendIndexWrite(t, at("edited.md"), []byte("# by hand\n"))
			mendIndexWrite(t, at("added.md"), []byte("# added\n"))
			if err := os.Remove(at("gone.md")); err != nil {
				t.Fatal(err)
			}
			var bad []byte
			if damage == nil {
				if err := os.Remove(index); err != nil {
					t.Fatal(err)
				}
			} else {
				bad = damage(mendIndexRead(t, index))
				mendIndexWrite(t, index, bad)
			}

			if said := r.MendIndex(t.Context(), time.Minute); !strings.HasPrefix(said, "built git's index "+index+" anew") {
				t.Errorf("said %q", said)
			}
			if kept := mendIndexRead(t, index+".damaged"); !bytes.Equal(kept, bad) || (kept == nil) != (damage == nil) {
				t.Errorf("kept %d bytes of the %d damaged", len(kept), len(bad))
			}
			uncommitted := " M edited.md\n D gone.md\n?? added.md\n"
			if got := must(t, r, Call{}, "status", "--porcelain"); got != uncommitted {
				t.Errorf("uncommitted after the mending:\n%swant\n%s", got, uncommitted)
			}
			if got := string(mendIndexRead(t, at("edited.md"))); got != "# by hand\n" {
				t.Errorf("the hand edit is %q", got)
			}

			mendIndexNext(t, r)
			if got := must(t, r, Call{}, "status", "--porcelain"); got != uncommitted {
				t.Errorf("uncommitted after the next commit:\n%s", got)
			}
			must(t, r, Call{}, "add", "--all")
			must(t, r, Call{}, "commit", "-m", "By hand")
			if got := must(t, r, Call{}, "show", "--name-status", "--no-renames", "--format=", "HEAD"); got != "A\tadded.md\nM\tedited.md\nD\tgone.md\n" {
				t.Errorf("the hand edits' commit holds %q", got)
			}
		})
	}
}

// A run stopped while it mended leaves a damaged or a missing index and
// its own leftovers: the next ends the work, and keeps one damaged
// file, the last.
func TestMendIndexEndsAMendingCutOff(t *testing.T) {
	for name, tc := range map[string]struct {
		index []byte // nil: moved aside already
		kept  string
	}{
		"before the damaged one is moved": {[]byte("torn"), "torn"},
		"after it":                        {nil, "earlier"},
	} {
		t.Run(name, func(t *testing.T) {
			r, index := mendIndexRepo(t)
			if err := os.Remove(index); err != nil {
				t.Fatal(err)
			}
			if tc.index != nil {
				mendIndexWrite(t, index, tc.index)
			}
			mendIndexWrite(t, index+".damaged", []byte("earlier"))
			mendIndexWrite(t, index+".new", []byte("half"))
			mendIndexWrite(t, index+".new.lock", nil)
			if said := r.MendIndex(t.Context(), time.Minute); said == "" {
				t.Error("said nothing")
			}
			if got := must(t, r, Call{}, "status", "--porcelain"); got != "" {
				t.Errorf("uncommitted: %s", got)
			}
			if got := string(mendIndexRead(t, index+".damaged")); got != tc.kept {
				t.Errorf("kept %q, want %q", got, tc.kept)
			}
			if left, _ := filepath.Glob(index + ".new*"); left != nil {
				t.Errorf("left %v", left)
			}
			mendIndexNext(t, r)
		})
	}
}

// What isn't a damaged index is left as it is, and nothing is said of it,
// but where git can't tell (no HEAD):
// a whole index with something staged, one written without a checksum, and
// an index git can't read for another reason or may be writing.
func TestMendIndexLeavesWhatIsNotDamaged(t *testing.T) {
	tear := func(t *testing.T, _ Repo, index string) { mendIndexWrite(t, index, []byte("torn")) }
	stage := func(t *testing.T, r Repo, _ string) {
		mendIndexWrite(t, filepath.Join(r.Dir, "staged.md"), []byte("# staged\n"))
		must(t, r, Call{}, "add", "staged.md")
	}
	for name, spoil := range map[string]func(t *testing.T, r Repo, index string){
		"whole": stage,
		"without a checksum": func(t *testing.T, r Repo, index string) {
			must(t, r, Call{}, "config", "index.skipHash", "true")
			stage(t, r, index)
		},
		"without a checksum, an object missing": func(t *testing.T, r Repo, index string) { // fsck would fail
			must(t, r, Call{}, "config", "index.skipHash", "true")
			stage(t, r, index)
			blob := strings.TrimSpace(must(t, r, Call{}, "rev-parse", "HEAD:kept.md"))
			if err := os.Remove(filepath.Join(r.Dir, ".git", "objects", blob[:2], blob[2:])); err != nil {
				t.Fatal(err)
			}
		},
		"a git may be writing it": func(t *testing.T, r Repo, index string) {
			tear(t, r, index)
			mendIndexWrite(t, index+".lock", nil)
		},
		"no HEAD": func(t *testing.T, r Repo, index string) {
			tear(t, r, index)
			if err := os.Remove(filepath.Join(r.Dir, ".git", "HEAD")); err != nil {
				t.Fatal(err)
			}
		},
		"no commit and no index": func(t *testing.T, r Repo, index string) {
			must(t, r, Call{}, "symbolic-ref", "HEAD", "refs/heads/none")
			if err := os.Remove(index); err != nil {
				t.Fatal(err)
			}
		},
		"a folder in its place": func(t *testing.T, _ Repo, index string) { // unreadable for root too, as no permission isn't
			if err := os.Remove(index); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(index, 0o700); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, index := mendIndexRepo(t)
			spoil(t, r, index)
			before, _ := os.ReadFile(index)
			said := r.MendIndex(t.Context(), time.Minute)
			after, _ := os.ReadFile(index)
			if !bytes.Equal(after, before) || (after == nil) != (before == nil) || (said != "") != (name == "no HEAD") {
				t.Errorf("index of %d bytes, was %d; said %q", len(after), len(before), said)
			}
			if left, _ := filepath.Glob(index + ".[dn]*"); left != nil {
				t.Errorf("made %v", left)
			}
		})
	}
}

// Where git can't build the index anew (the last commit's files are gone),
// the damaged one stays in its place, and the log says so.
func TestMendIndexKeepsOneItCantBuildAnew(t *testing.T) {
	r, index := mendIndexRepo(t)
	tree := strings.TrimSpace(must(t, r, Call{}, "rev-parse", "HEAD^{tree}"))
	if err := os.Remove(filepath.Join(r.Dir, ".git", "objects", tree[:2], tree[2:])); err != nil {
		t.Fatal(err)
	}
	mendIndexWrite(t, index, []byte("torn"))
	said := r.MendIndex(t.Context(), time.Minute)
	if got := string(mendIndexRead(t, index)); got != "torn" || !strings.Contains(said, "could not be built anew") {
		t.Errorf("index %q; said %q", got, said)
	}
	if left, _ := filepath.Glob(index + ".*"); left != nil {
		t.Errorf("made %v", left)
	}
}

// mendIndexGitScript puts a git before the real one on PATH: body, then
// the real one with the same arguments.
func mendIndexGitScript(t *testing.T, body string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\n" + body + "\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A whole index costs no git call, whichever checksum it ends in; one cut
// short does, and is built anew.
func TestMendIndexAsksGitNothingOfAWholeOne(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			r, index := mendIndexRepo(t, "--object-format="+format)
			asked := filepath.Join(t.TempDir(), "asked")
			mendIndexGitScript(t, "echo \"$@\" >> '"+asked+"'")
			said := r.MendIndex(t.Context(), time.Minute)
			if got := mendIndexRead(t, asked); got != nil || said != "" {
				t.Errorf("git was asked: %s; said %q", got, said)
			}
			whole := mendIndexRead(t, index)
			mendIndexWrite(t, index, whole[:len(whole)-1])
			said = r.MendIndex(t.Context(), time.Minute)
			if got := mendIndexRead(t, asked); got == nil || !strings.HasPrefix(said, "built") {
				t.Errorf("cut short: git was asked %q; said %q", got, said)
			}
			if got := must(t, r, Call{}, "status", "--porcelain"); got != "" {
				t.Errorf("uncommitted after the mending: %s", got)
			}
		})
	}
}

// An index that fails its checksum and on which git fails without calling
// it damaged (it crashes on a version 4 one with zeros at its end) is
// left, and the line says so and what to do, which helps.
func TestMendIndexSaysWhatGitCantTell(t *testing.T) {
	r, index := mendIndexRepo(t)
	mendIndexWrite(t, index, []byte("torn"))
	mendIndexGitScript(t, "[ \"$1\" = fsck ] && exit 139")
	said := r.MendIndex(t.Context(), time.Minute)
	for _, words := range []string{index + " may be damaged and was left", "code 139", "stop Zonewiki and any git there", "move that file and any index.lock beside it away"} {
		if !strings.Contains(said, words) {
			t.Errorf("%q isn't in %q", words, said)
		}
	}
	if got := string(mendIndexRead(t, index)); got != "torn" {
		t.Errorf("the index is %q", got)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if said := r.MendIndex(t.Context(), time.Minute); !strings.HasPrefix(said, "built") {
		t.Errorf("with the index moved away: said %q", said)
	}
	mendIndexNext(t, r)
}

// An index with nothing in it, empty or only zeros, doesn't take the place
// of the damaged one kept before, which may still hold what was staged.
func TestMendIndexKeepsTheEarlierOneBeforeAnEmptyOne(t *testing.T) {
	for name, bad := range map[string][]byte{"empty": nil, "only zeros": make([]byte, 500)} {
		t.Run(name, func(t *testing.T) {
			r, index := mendIndexRepo(t)
			mendIndexWrite(t, index+".damaged", []byte("earlier"))
			mendIndexWrite(t, index, bad)
			said := r.MendIndex(t.Context(), time.Minute)
			if !strings.HasPrefix(said, "built") || strings.Contains(said, "kept") {
				t.Errorf("said %q", said)
			}
			if got := string(mendIndexRead(t, index+".damaged")); got != "earlier" {
				t.Errorf("kept %q", got)
			}
			if got := must(t, r, Call{}, "status", "--porcelain"); got != "" {
				t.Errorf("uncommitted: %s", got)
			}
		})
	}
}

// An index the mending built, cut short before the next save, is damaged
// wherever the cut is: git's read-tree writes no file times, so it can end
// in zeros as one written without a checksum does, and git then reads
// files without an object id out of it. It doesn't take the place of the
// one kept at the power cut before, which lists what was only staged.
func TestMendIndexSeesItsOwnOneCutShort(t *testing.T) {
	r, index := mendIndexRepo(t)
	staged := filepath.Join(r.Dir, "staged.md")
	mendIndexWrite(t, staged, []byte("# staged\n"))
	must(t, r, Call{}, "add", "--", "staged.md")
	if err := os.Remove(staged); err != nil {
		t.Fatal(err)
	}
	first := mendIndexRead(t, index)
	first = first[:len(first)-1]
	mendIndexWrite(t, index, first)
	if said := r.MendIndex(t.Context(), time.Minute); !strings.HasPrefix(said, "built") {
		t.Fatalf("said %q", said)
	}
	whole, cuts, last := mendIndexRead(t, index), 0, 0
	for n := range whole {
		if n < 20 || !bytes.Equal(whole[n-20:n], make([]byte, 20)) {
			continue // no checksum left out: fsck's (TestMendIndexBuildsADamagedOneAnew)
		}
		cuts, last = cuts+1, n
		mendIndexWrite(t, index, whole[:n])
		if said := r.MendIndex(t.Context(), time.Minute); !strings.HasPrefix(said, "built") || strings.Contains(said, "kept") {
			t.Errorf("cut to %d of %d bytes: said %q", n, len(whole), said)
		}
	}
	if cuts == 0 {
		t.Fatal("no cut ends in zeros")
	}
	kept := Repo{Dir: r.Dir, Env: []string{"GIT_INDEX_FILE=.git/index.damaged"}}
	if got := must(t, kept, Call{}, "ls-files"); !strings.Contains(got, "staged.md\n") {
		t.Errorf("index.damaged lists %q, not what was staged before the first power cut", got)
	}

	// With none kept before, it is.
	if err := os.Remove(index + ".damaged"); err != nil {
		t.Fatal(err)
	}
	mendIndexWrite(t, index, whole[:last])
	if said := r.MendIndex(t.Context(), time.Minute); !strings.Contains(said, "kept as "+index+".damaged") {
		t.Errorf("none kept before: said %q", said)
	}
	if !bytes.Equal(mendIndexRead(t, index+".damaged"), whole[:last]) {
		t.Error("none kept before: index.damaged isn't the damaged index")
	}
	mendIndexNext(t, r)
}

// With no commit there is nothing to build a damaged index from: it and
// the one kept before stay, and the line says what helps, which does.
func TestMendIndexSaysWhatHelpsWithoutACommit(t *testing.T) {
	r, index := mendIndexRepo(t)
	must(t, r, Call{}, "symbolic-ref", "HEAD", "refs/heads/none")
	mendIndexWrite(t, index, nil)
	mendIndexWrite(t, index+".damaged", []byte("earlier"))
	said := r.MendIndex(t.Context(), time.Minute)
	for _, words := range []string{"could not be built anew", "if nothing was ever committed there, stop Zonewiki and any git there, move that file away"} {
		if !strings.Contains(said, words) {
			t.Errorf("%q isn't in %q", words, said)
		}
	}
	if now, kept := mendIndexRead(t, index), string(mendIndexRead(t, index+".damaged")); now == nil || len(now) > 0 || kept != "earlier" {
		t.Errorf("the index is %q, the one kept %q", now, kept)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if said := r.MendIndex(t.Context(), time.Minute); said != "" {
		t.Errorf("with the index moved away: said %q", said)
	}
	mendIndexNext(t, r)
}
