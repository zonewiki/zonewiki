package spacerepo

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/history"
)

// stagedRepoGit runs git in dir with a test's committer, failing the
// test where it fails: its output.
func stagedRepoGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@x"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestStagedRepoFetchListCommit: a repository staged from another's
// branch lists its head's entries, reads a blob, checks out and commits
// as Zonewiki at the date given, with the file it is told to add and no
// other, so that twice gives one sha.
func TestStagedRepoFetchListCommit(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	src := t.TempDir()
	stagedRepoGit(t, src, "init", "-q", "-b", "trunk")
	if err := os.WriteFile(filepath.Join(src, "a b.md"), []byte("text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stagedRepoGit(t, src, "add", "-A")
	stagedRepoGit(t, src, "commit", "-q", "-m", "one")
	var shas []string
	for range 2 {
		s := StagedRepo{Dir: t.TempDir(), Ctx: context.Background()}
		if err := s.Init(); err != nil {
			t.Fatal(err)
		}
		if err := s.FetchSkeleton(filepath.Join(src, ".git"), "trunk"); err != nil {
			t.Fatal(err)
		}
		entries, err := s.ListHead()
		if err != nil || len(entries) != 1 || entries[0].Path != "a b.md" || entries[0].Mode != "100644" || entries[0].Type != "blob" {
			t.Fatalf("entries %v %v", entries, err)
		}
		if b, err := s.ReadBlob(entries[0].ID); err != nil || string(b) != "text\n" {
			t.Errorf("blob %q %v", b, err)
		}
		if err := s.CheckOut(); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{".gitignore", "left.md"} {
			if err := os.WriteFile(filepath.Join(s.Dir, name), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.CommitAdopted("Adopt", 1700000000, "none.md"); err == nil {
			t.Error("a file that isn't there added: no error")
		}
		sha, err := s.CommitAdopted("Adopt\n\nZone-Space: dev", 1700000000, ".gitignore")
		if err != nil {
			t.Fatal(err)
		}
		if who := stagedRepoGit(t, s.Dir, "log", "-1", "--format=%an %cn %at %ct"); who != history.OwnName+" "+history.OwnName+" 1700000000 1700000000" {
			t.Errorf("commit by %q", who)
		}
		if files := stagedRepoGit(t, s.Dir, "ls-tree", "--name-only", "HEAD"); files != ".gitignore\na b.md" {
			t.Errorf("committed %q, want the file added and not the other", files)
		}
		shas = append(shas, sha)
	}
	if shas[0] != shas[1] {
		t.Errorf("two commits at one date: %v", shas)
	}
	s := StagedRepo{Dir: t.TempDir(), Ctx: context.Background()}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	if err := s.FetchSkeleton(filepath.Join(src, ".git"), "-bad"); err == nil {
		t.Error("a bad branch: no error")
	}
	if entries, err := (StagedRepo{Dir: s.Dir}).ListHead(); err == nil {
		t.Errorf("no commit yet: entries %v, no error", entries)
	}
}

// TestZoneAuthorsIn: a history with a commit by an @zone or an @leaf
// address says so with the commit, and so does one with a commit whose
// message names such a co-author, as the history reads one
// (history.TestCoWritersOfAMessage); one without doesn't; a folder git can't read is an error, never "none".
func TestZoneAuthorsIn(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for author, want := range map[string]bool{"": false, "alice <alice@zone>": true, "bob <bob@leaf>": true, "carol <carol@zone.example>": false} {
		dir := t.TempDir()
		stagedRepoGit(t, dir, "init", "-q")
		args := []string{"commit", "-q", "--allow-empty", "-m", "a"}
		if author != "" {
			args = append(args, "--author", author)
		}
		stagedRepoGit(t, dir, args...)
		id := map[bool]string{true: stagedRepoGit(t, dir, "rev-parse", "HEAD")}[want]
		stagedRepoGit(t, dir, "commit", "-q", "--allow-empty", "-m", "b")
		if got, co, err := ZoneAuthorsIn(context.Background(), dir); got != id || co != "" || err != nil {
			t.Errorf("%q: %q, co-author %q, %v; want %q alone", author, got, co, err, id)
		}
	}
	for message, want := range map[string]bool{
		"a\n\nCo-authored-by: alice <alice@zone>":                                 true,
		"a\n\nCo-authored-by: bob <bob@leaf>":                                     true,
		"a\n\nco-AUTHORED-by:   alice <alice@zone>  \nSigned-off-by: dan <dan@x>": true,
		"a\n\nCo-authored-by: dan <dan@x>\nCo-authored-by: alice <alice@zone>":    true,
		"a\n\nCo-authored-by: dan <dan@x>":                                        false,
		"a\n\nCo-authored-by: carol <carol@zone.example>":                         false,
		"a\n\nCo-authored-by : alice <alice@zone>":                                true,
		"a\n\nCo-authored-by:\n alice <alice@zone>":                               true,
		// A name that holds an address itself.
		"a\n\nCo-authored-by: alice@zone> <alice@zone>@zone>":                 true,
		"a\n\nCo-authored-by: alice@leaf> <alice@leaf>@zone>":                 true,
		"a\n\nCo-authored-by: admin (alice@zone>) <admin (alice@zone>)@zone>": true,
		// No co-writer the history shows: a line of the body, a quoted one,
		// another trailer, prose.
		"a\n\nCo-authored-by: alice <alice@zone>\n\nMore of the text.": false,
		"a\n\n> Co-authored-by: alice <alice@zone>":                    false,
		"a\n\nSigned-off-by: alice <alice@zone>":                       false,
		"The tests commit as bob <bob@zone> now, or bob <bob@leaf>.":   false,
		"a\n\nCo-authored-by: <@zone>":                                 false,
		"a\n\nCo-authored-by: alice <bob@zone>":                        false,
	} {
		dir := t.TempDir()
		stagedRepoGit(t, dir, "init", "-q")
		stagedRepoGit(t, dir, "commit", "-q", "--allow-empty", "-m", message)
		id := map[bool]string{true: stagedRepoGit(t, dir, "rev-parse", "HEAD")}[want]
		stagedRepoGit(t, dir, "commit", "-q", "--allow-empty", "-m", "b")
		if got, co, err := ZoneAuthorsIn(context.Background(), dir); got != "" || co != id || err != nil {
			t.Errorf("%q: %q, co-author %q, %v; want a co-author by %q", message, got, co, err, id)
		}
	}
	// A commit whose header names an encoding is judged as git converts it; one
	// it can't convert is an error. UTF-7 has no "+" of a time zone.
	for name, c := range map[string]struct {
		encoding, author, zone, with string
		by, co, fails                bool
	}{
		"an author in UTF-7":                {encoding: "UTF-7", author: "alice <alice+AEA-zone>", by: true},
		"a co-author in UTF-7":              {encoding: "UTF-7", with: "alice <alice+AEA-zone>", co: true},
		"an old history's encoding":         {encoding: "ISO-8859-1", author: "Ren\xe9 <rene@x>", with: "Ren\xe9 <rene@x>"},
		"nothing to convert":                {encoding: "utf8", author: "Rene <rene@x>", zone: "+0000"},
		"an author git can't convert":       {encoding: "UTF-7", author: "alice <alice+AEA-zone>", zone: "+0000", fails: true},
		"a co-author git can't convert":     {encoding: "x-no-encoding", with: "alice <alice+AEA-zone>", fails: true},
		"UTF-16, which makes no text of it": {encoding: "UTF-16", author: "alice <alice@zone>", fails: true},
		"a second address once it is UTF-8": {encoding: "UTF-7", author: "alice +ADw-foo+AEA-x+AD4- <alice@zone>", fails: true},
	} {
		dir := t.TempDir()
		stagedRepoGit(t, dir, "init", "-q")
		stagedRepoGit(t, dir, "commit", "-q", "--allow-empty", "-m", "a")
		zone := cmp.Or(c.zone, "-0100")
		raw := "tree " + stagedRepoGit(t, dir, "rev-parse", "HEAD^{tree}") + "\nauthor " + cmp.Or(c.author, "T <t@x>") + " 1700000000 " + zone +
			"\ncommitter T <t@x> 1700000000 " + zone + "\nencoding " + c.encoding + "\n\na\n\nCo-authored-by: " + cmp.Or(c.with, "dan <dan@x>") + "\n"
		if c.encoding == "UTF-16" && len(raw)%2 == 1 { // an even count of bytes, which git converts, into no text
			raw += "\n"
		}
		file := filepath.Join(t.TempDir(), "commit")
		if err := os.WriteFile(file, []byte(raw), 0o666); err != nil {
			t.Fatal(err)
		}
		stagedRepoGit(t, dir, "reset", "-q", "--soft", stagedRepoGit(t, dir, "hash-object", "-t", "commit", "-w", file))
		stagedRepoGit(t, dir, "commit", "-q", "--allow-empty", "-m", "b")
		if by, co, err := ZoneAuthorsIn(context.Background(), dir); (by != "") != c.by || (co != "") != c.co || (err != nil) != c.fails {
			t.Errorf("%s: %q, co-author %q, %v; want one: %v, %v, an error: %v", name, by, co, err, c.by, c.co, c.fails)
		}
	}
	if _, _, err := ZoneAuthorsIn(context.Background(), t.TempDir()); err == nil {
		t.Error("no repository: no error")
	}
	// A history that breaks off behind its head could hide one.
	dir := t.TempDir()
	stagedRepoGit(t, dir, "init", "-q")
	stagedRepoGit(t, dir, "commit", "-q", "--allow-empty", "-m", "a")
	lost := stagedRepoGit(t, dir, "rev-parse", "HEAD")
	stagedRepoGit(t, dir, "commit", "-q", "--allow-empty", "-m", "b")
	stagedRepoGit(t, dir, "commit", "-q", "--allow-empty", "-m", "c") // git says this one, then fails
	if err := os.Remove(filepath.Join(dir, ".git", "objects", lost[:2], lost[2:])); err != nil {
		t.Fatal(err)
	}
	if by, co, err := ZoneAuthorsIn(context.Background(), dir); err == nil {
		t.Errorf("a lost commit: %q, co-author %q, no error", by, co)
	}
	// One that shows both before it is enough: the rest isn't read.
	stagedRepoGit(t, dir, "commit", "-q", "--allow-empty", "--author", "alice <alice@zone>", "-m", "d", "-m", "Co-authored-by: bob <bob@zone>")
	if by, co, err := ZoneAuthorsIn(context.Background(), dir); by == "" || co == "" || err != nil {
		t.Errorf("both before a lost commit: %q, co-author %q, %v", by, co, err)
	}
}

// TestStagedHistoryNotWhollySaid: where git fails, says less than was asked or
// stops within a commit, whether a user is named and what the history holds
// are errors, never "none" nor less than there is. Not in parallel: usersGit.
func TestStagedHistoryNotWhollySaid(t *testing.T) {
	const authors = "--format=%H%x00%e%x00%an <%ae>%x00%B"
	for name, c := range map[string]struct {
		word, then string // usersGit's
		facts      bool   // History is asked, else ZoneAuthorsIn
		says       string
	}{
		"no commit":                    {authors, "exit 0", false, "it said none"},
		"half a commit":                {authors, "printf 'abc\\0\\0T <t@x>'; exit 0", false, "ended within a commit"},
		"the encoded not read":         {"--no-walk=unsorted", usersGitFails, false, "in another encoding: git log: fatal: failing on purpose"},
		"an encoded one left out":      {"--no-walk=unsorted", "exit 0", false, "read 0 of the history's 1 commits"},
		"no commit to report":          {"--format=%an <%ae>%x00%cn <%ce>", "exit 0", true, "said no commit"},
		"an author, but no committer":  {"--format=%an <%ae>%x00%cn <%ce>", "printf 'T <t@x>\\0'; exit 0", true, "without a committer"},
		"the paths to report not read": {"--name-only", usersGitFails, true, "can't read the paths"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			stagedRepoGit(t, dir, "init", "-q")
			stagedRepoGit(t, dir, "-c", "i18n.commitEncoding=ISO-8859-1", "commit", "-q", "--allow-empty", "-m", "a")
			ask := func() (none bool, err error) {
				if c.facts {
					h, err := StagedRepo{Dir: dir}.History()
					return h.Commits == 0 && h.People == 0 && h.Paths == nil, err
				}
				by, co, err := ZoneAuthorsIn(context.Background(), dir)
				return by == "" && co == "", err
			}
			if _, err := ask(); err != nil {
				t.Fatalf("with a whole git: %v", err)
			}
			usersGit(t, c.word, c.then)
			if none, err := ask(); !none || err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%v; want %q", err, c.says)
			}
		})
	}
}

// TestStagedRepoHistoryPinsDiffMerges: the host's log.diffMerges=off
// (which makes -m name nothing of a merge) still has History name the
// path only a merge's resolution added: TestStagedRepoHistoryFacts run
// in a child whose global config says so (a child, as gitrepo takes the
// environment once).
func TestStagedRepoHistoryPinsDiffMerges(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	host := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(host, []byte("[log]\n\tdiffMerges = off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestStagedRepoHistoryFacts$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+host)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: TestStagedRepoHistoryFacts") {
		t.Fatalf("with log.diffMerges=off: %v\n%s", err, out)
	}
}

// TestStagedRepoEmptyHeadAndHostFormat: a head whose tree is empty lists
// no entries (no error), and a host whose git makes SHA-256
// repositories by default still stages a SHA-1 history. The host's
// default is set in a child process before it starts: gitrepo copies
// the environment once, when the package starts, so a t.Setenv never
// reaches the staged repository's git.
func TestStagedRepoEmptyHeadAndHostFormat(t *testing.T) {
	t.Parallel()
	if src := os.Getenv("STAGED_REPO_FORMAT_SRC"); src != "" {
		stagedRepoFormatStage(t, src)
		return
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	src := t.TempDir()
	stagedRepoGit(t, src, "init", "-q", "-b", "main", "--object-format=sha1")
	stagedRepoGit(t, src, "commit", "-q", "--allow-empty", "-m", "empty")
	stagedRepoFormatStage(t, src)
	host := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(host, []byte("[init]\n\tdefaultObjectFormat = sha256\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestStagedRepoEmptyHeadAndHostFormat$", "-test.count=1")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+host, "GIT_DEFAULT_HASH=sha256", "STAGED_REPO_FORMAT_SRC="+src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("on a SHA-256 host: %v\n%s", err, out)
	}
}

// stagedRepoFormatStage: a repository staged from src's main is SHA-1
// and lists src's empty head as no entries.
func stagedRepoFormatStage(t *testing.T, src string) {
	s := StagedRepo{Dir: t.TempDir(), Ctx: context.Background()}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	if format := stagedRepoGit(t, s.Dir, "rev-parse", "--show-object-format"); format != "sha1" {
		t.Errorf("staged in %s", format)
	}
	if err := s.FetchSkeleton(filepath.Join(src, ".git"), "main"); err != nil {
		t.Fatalf("a SHA-1 history: %v", err)
	}
	if entries, err := s.ListHead(); len(entries) != 0 || err != nil {
		t.Errorf("an empty head: %v %v", entries, err)
	}
}

// TestStagedRepoHistoryFacts: History counts the head's commits, a side
// branch's and a merge's included, and the people the members will read
// in it, authors and committers by name and address as written (a
// .mailmap in the tree folds none; a committer who wrote no commit
// counts), and names every path the history ever held: one deleted, a
// rename's old name, one only a merge's resolution added and another
// merge's removed. A repository git can't read is an error, never no
// history.
func TestStagedRepoHistoryFacts(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	src := t.TempDir()
	write := func(rel, text string) {
		if err := os.WriteFile(filepath.Join(src, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(who string, args ...string) {
		name, mail, _ := strings.Cut(who, " ")
		stagedRepoGit(t, src, "add", "-A")
		stagedRepoGit(t, src, append([]string{"-c", "user.name=" + name, "-c", "user.email=" + mail, "commit", "-q"}, args...)...)
	}
	stagedRepoGit(t, src, "init", "-q", "-b", "main")
	write("keep.md", "k\n")
	write("gone.md", "g\n")
	write(".mailmap", "Anna <anna@a.org> <anna@b.org>\n")
	commit("Anna anna@a.org", "-m", "one")
	stagedRepoGit(t, src, "rm", "-q", "gone.md")
	stagedRepoGit(t, src, "mv", "keep.md", "kept.md")
	commit("Anna anna@b.org", "-m", "two")
	stagedRepoGit(t, src, "checkout", "-q", "-b", "side")
	write("side.md", "s\n")
	commit("GitHub noreply@github.com", "--author=Bob <bob@x>", "-m", "side")
	stagedRepoGit(t, src, "checkout", "-q", "main")
	stagedRepoGit(t, src, "-c", "user.name=T", "-c", "user.email=t@x", "merge", "-q", "--no-ff", "--no-commit", "side")
	write("merged.md", "m\n")
	commit("Bob bob@x", "-m", "merge")
	stagedRepoGit(t, src, "checkout", "-q", "-b", "side2", "side")
	write("side2.md", "s\n")
	commit("Bob bob@x", "-m", "side2")
	stagedRepoGit(t, src, "checkout", "-q", "main")
	stagedRepoGit(t, src, "-c", "user.name=T", "-c", "user.email=t@x", "merge", "-q", "--no-ff", "--no-commit", "side2")
	stagedRepoGit(t, src, "rm", "-q", "merged.md")
	commit("Bob bob@x", "-m", "merge again")
	s := StagedRepo{Dir: t.TempDir(), Ctx: context.Background()}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	if err := s.FetchSkeleton(filepath.Join(src, ".git"), "main"); err != nil {
		t.Fatal(err)
	}
	h, err := s.History()
	if err != nil {
		t.Fatal(err)
	}
	if h.Commits != 6 || h.People != 4 {
		t.Errorf("commits %d, people %d: want 6, 4", h.Commits, h.People)
	}
	for _, rel := range []string{"keep.md", "kept.md", "gone.md", ".mailmap", "side.md", "side2.md", "merged.md"} {
		if !h.Paths[rel] {
			t.Errorf("%q not among the history's paths %v", rel, h.Paths)
		}
	}
	if len(h.Paths) != 7 {
		t.Errorf("paths %v: want 7", h.Paths)
	}
	if _, err := (StagedRepo{Dir: t.TempDir(), Ctx: context.Background()}).History(); err == nil {
		t.Error("no repository: no error")
	}
}
