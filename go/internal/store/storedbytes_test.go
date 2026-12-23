package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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

// So does the repository a start makes of a folder that has none.
func TestGitSetupStoresFilesAsTheyAre(t *testing.T) {
	// A raw store: a folder before its start, which has no repository.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps.History = true
	storedBytesWrite(t, st.Cfg.Data)
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	storedBytesHeld(t, st.Cfg.Data, nil)
}

// And the one an adopted history is staged in: a file whose stored form
// such an attribute gave it once is checked out as stored, and shows no
// change.
func TestStagedRepoStoresFilesAsTheyAre(t *testing.T) {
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

// A repository whose attributes can't be written isn't made: its files
// would follow what a .gitattributes says.
func TestMakeSpaceRepoFailsWithoutItsAttributes(t *testing.T) {
	dir := t.TempDir()
	run := makeRepoRun(dir)
	git := run.Git
	run.Git = func(env []string, args ...string) GitResult {
		res := git(env, args...)
		if args[0] == "init" {
			if err := os.MkdirAll(filepath.Join(dir, ".git", "info", "attributes"), 0o777); err != nil {
				t.Fatal(err)
			}
		}
		return res
	}
	if _, err := MakeSpaceRepo(dir, "a", 1700000000, run); err == nil {
		t.Error("made though its attributes can't be written")
	}
}

// A start that can't write the attributes of the repository it makes goes
// no further, as where git init fails: it says so, adds nothing, and takes
// its new .git away, so the next start begins again. Run as a process of
// its own, on a host whose git template has a folder where the attributes
// go (gitrepo takes the environment as the process starts).
func TestGitSetupWithoutItsAttributesBeginsAgain(t *testing.T) {
	inTheWay := os.Getenv("STORED_BYTES_TEMPLATE")
	if inTheWay == "" {
		template := t.TempDir()
		inTheWay = filepath.Join(template, "info", "attributes")
		if err := os.MkdirAll(inTheWay, 0o777); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1")
		cmd.Env = append(os.Environ(), "GIT_TEMPLATE_DIR="+template, "STORED_BYTES_TEMPLATE="+inTheWay)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("on the host with the template: %v\n%s", err, out)
		}
		return
	}
	// A raw store: a folder before its start, which has no repository.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps.History = true
	storedBytesWrite(t, st.Cfg.Data)
	said := finishStderr(t, func() { err = st.GitSetup() })
	if err != nil || !strings.Contains(said, "so there is no history") {
		t.Errorf("the start: %v, log %q", err, said)
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, ".git")); !os.IsNotExist(err) {
		t.Errorf("the repository is still there: %v", err)
	}
	if err := os.Remove(inTheWay); err != nil {
		t.Fatal(err)
	}
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	storedBytesHeld(t, st.Cfg.Data, nil)
}

// A repository made by someone else between the look and Zonewiki's git init,
// which says it found one, is never taken away: an error stops the start.
func TestGitSetupKeepsARepositoryMadeMeanwhile(t *testing.T) {
	// A raw store: a folder before its start, where a repository is made meanwhile.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps.History = true
	git := filepath.Join(st.Cfg.Data, ".git")
	makeRepoGit(t, st.Cfg.Data, "init", "-q")
	if err := os.MkdirAll(filepath.Join(git, "info", "attributes"), 0o777); err != nil {
		t.Fatal(err)
	}
	r := st.repoOf("")
	if _, err := r.initHere(st.Cfg.Data); err == nil || !strings.Contains(err.Error(), "the repository in "+st.Cfg.Data) {
		t.Errorf("the start: %v; want an error naming %s", err, st.Cfg.Data)
	}
	if _, err := os.Stat(git); err != nil {
		t.Errorf("the repository went: %v", err)
	}
}

// A repository that was there stays, whatever its attributes are.
func TestGitSetupKeepsARepositoryThatWasThere(t *testing.T) {
	// A raw store: a folder before its start, which has a repository.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps.History = true
	makeRepoGit(t, st.Cfg.Data, "init", "-q")
	info := filepath.Join(st.Cfg.Data, ".git", "info")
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
