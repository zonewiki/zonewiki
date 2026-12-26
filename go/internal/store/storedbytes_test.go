package store

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// storedBytesAttributes: a committed .gitattributes that asks for all git
// could change between a file and what it stores, by a macro too.
const storedBytesAttributes = "[attr]all filter=up ident eol=crlf\n[attr]text filter=up\n*.md all text\nwide.md working-tree-encoding=UTF-32LE\n"

// storedBytesText: a text each of those would change.
const storedBytesText = "one\r\ntwo $Id$\nthree\n"

// storedBytesHost: the environment of a git on a host whose own config
// has the filter up, a macro and attributes of its own, and autocrlf.
func storedBytesHost(t *testing.T) []string {
	t.Helper()
	home := t.TempDir()
	config, attributes := filepath.Join(home, "config"), filepath.Join(home, "attributes")
	for path, text := range map[string]string{
		config:     "[filter \"up\"]\n\tclean = tr a-z A-Z\n\tsmudge = tr a-z A-Z\n[core]\n\tautocrlf = true\n\tattributesFile = " + attributes + "\n",
		attributes: "[attr]hosts filter=up\n*.md hosts\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return []string{"GIT_CONFIG_GLOBAL=" + config}
}

// storedBytesWrite: the attributes and two pages written in dir.
func storedBytesWrite(t *testing.T, dir string) {
	t.Helper()
	for name, text := range map[string]string{".gitattributes": storedBytesAttributes, "p.md": storedBytesText, "wide.md": storedBytesText} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
}

// storedBytesHeld: git in dir stores the pages as they are on disk, writes
// them out as it stores them, and shows nothing changed, run with env.
func storedBytesHeld(t *testing.T, dir string, env []string) {
	t.Helper()
	run := func(args ...string) string {
		res := makeRepoRun(dir).Git(env, args...)
		if res.Code != 0 {
			t.Fatalf("git %v: %s", args, res.Stderr)
		}
		return res.Stdout
	}
	for _, name := range []string{"p.md", "wide.md"} {
		// Not by gitrepo, which gives a git's lines without their CRs.
		if got := stagedRepoGit(t, dir, "cat-file", "blob", "HEAD:"+name); got+"\n" != storedBytesText {
			t.Errorf("%s is stored as %.80q, want its bytes", name, got)
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run("reset", "-q", "--hard")
	for _, name := range []string{"p.md", "wide.md"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != storedBytesText {
			t.Errorf("%s is written out as %.80q (%v), want its bytes", name, b, err)
		}
	}
	if got := run("status", "--porcelain"); got != "" {
		t.Errorf("shown as changed: %q", got)
	}
}

// A space's repository stores its files byte for byte whatever a
// .gitattributes in it, or the host's git config, says.
func TestMakeSpaceRepoStoresFilesAsTheyAre(t *testing.T) {
	t.Parallel()
	env, dir := storedBytesHost(t), t.TempDir()
	storedBytesWrite(t, dir)
	run := SpaceRepoRun{Git: func(more []string, args ...string) GitResult {
		return makeRepoRun(dir).Git(append(slices.Clone(env), more...), args...)
	}}
	if _, err := MakeSpaceRepo(dir, "a", 1700000000, run); err != nil {
		t.Fatal(err)
	}
	storedBytesHeld(t, dir, env)
}

// So does the one an adopted history is staged in: a file whose stored form
// such an attribute gave it once is checked out as stored, and shows no
// change.
func TestStagedRepoStoresFilesAsTheyAre(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	storedBytesWrite(t, src)
	makeRepoGit(t, src, "init", "-q", "-b", "trunk")
	if err := os.WriteFile(filepath.Join(src, ".git", "info", "attributes"), []byte("* -filter !working-tree-encoding -text -ident\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	stagedRepoGit(t, src, "add", "-A")
	stagedRepoGit(t, src, "commit", "-q", "-m", "one")
	s := StagedRepo{Dir: t.TempDir(), Ctx: context.Background()}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	if err := s.FetchSkeleton(filepath.Join(src, ".git"), "trunk"); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckOut(); err != nil {
		t.Fatal(err)
	}
	storedBytesHeld(t, s.Dir, nil)
}

// A repository whose attributes can't be written, or whose maker is
// stopped before them, isn't made: its files would follow what a
// .gitattributes says. Begun again there, it has them.
func TestMakeSpaceRepoFailsWithoutItsAttributes(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"can't be written", "stopped before"} {
		t.Run(how, func(t *testing.T) {
			env, dir := storedBytesHost(t), t.TempDir()
			storedBytesWrite(t, dir)
			whole := SpaceRepoRun{Git: func(more []string, args ...string) GitResult {
				return makeRepoRun(dir).Git(append(slices.Clone(env), more...), args...)
			}}
			attributes, run := filepath.Join(dir, ".git", "info", "attributes"), whole
			run.Git = func(more []string, args ...string) GitResult {
				res := whole.Git(more, args...)
				if args[0] != "init" {
					return res
				}
				if how == "stopped before" {
					return GitResult{Code: 1, Stderr: "stopped"} // its .git made by then
				}
				if err := os.MkdirAll(attributes, 0o777); err != nil {
					t.Fatal(err)
				}
				return res
			}
			if sha, err := MakeSpaceRepo(dir, "a", 1700000000, run); err == nil || sha != "" {
				t.Errorf("made without its attributes: %q, %v", sha, err)
			}
			if err := os.Remove(attributes); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if _, err := MakeSpaceRepo(dir, "a", 1700000000, whole); err != nil {
				t.Fatalf("begun again: %v", err)
			}
			storedBytesHeld(t, dir, env)
		})
	}
}

// A repository that was there stays, whatever its attributes are.
func TestGitSetupKeepsARepositoryThatWasThere(t *testing.T) {
	t.Parallel()
	st := mainByHand(t)
	dir := filepath.Join(st.Cfg.Data, "main")
	makeRepoGit(t, dir, "init", "-q")
	info := filepath.Join(dir, ".git", "info")
	if err := os.MkdirAll(filepath.Join(info, "attributes"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(info, "attributes")); err != nil {
		t.Errorf("the repository went: %v", err)
	}
}
