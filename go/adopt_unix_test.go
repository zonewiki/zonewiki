//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// adoptFrameCommit: a commit id, for a journal a test writes.
const adoptFrameCommit = "0123456789abcdef0123456789abcdef01234567"

// adoptFrameSource: the source beside the wiki at dir (adoptFrameWiki).
func adoptFrameSource(dir string) string { return filepath.Join(filepath.Dir(dir), "dev") }

// adoptFrameArgs: args with SRC as the source beside the wiki of getenv.
func adoptFrameArgs(getenv func(string) string, args []string) []string {
	args = slices.Clone(args)
	for i, a := range args {
		if a == "SRC" {
			args[i] = adoptFrameSource(getenv("ZONE_DATA"))
		}
	}
	return args
}

// adoptFrameWiki: a stopped wiki in format 4 and beside it the folder dev
// (adoptFrameSource), a repository git made (on main, one commit of a
// page); the wiki's folder and environment.
func adoptFrameWiki(t *testing.T) (string, func(string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := filepath.Join(t.TempDir(), "w")
	for rel, text := range map[string]string{store.FormatFileName: "4\n", ".zone/spaces/main": "", ".zone/config": "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n[user bob]\npassword = " + people.HashPassword("bob-pw") + "\n", "../dev/page.md": "# A page\n"} {
		adoptFrameWrite(t, dir, rel, text)
	}
	dev := adoptFrameSource(dir)
	adoptFrameGit(t, dev, "init", "-q", "-b", "main")
	adoptFrameCommitAll(t, dev)
	return dir, func(k string) string {
		if k == "ZONE_DATA" {
			return dir
		}
		return ""
	}
}

// adoptFrameSpaceAdd runs zonewiki space add with args in the wiki of
// getenv: its exit code and stderr.
func adoptFrameSpaceAdd(getenv func(string) string, args ...string) (int, string) {
	var errs strings.Builder
	code := spaceMain(wiki.NewWiki(), append([]string{"add"}, args...), getenv, io.Discard, &errs)
	return code, errs.String()
}

// adoptFrameRun runs zonewiki space adopt with args (SRC: the source): its exit code,
// stdout and stderr.
func adoptFrameRun(getenv func(string) string, args ...string) (int, string, string) {
	var out, errs bytes.Buffer
	code := spaceMain(wiki.NewWiki(), append([]string{"adopt"}, adoptFrameArgs(getenv, args)...), getenv, &out, &errs)
	return code, out.String(), errs.String()
}

// adoptFrameRefused: the words of the refused lines of stderr, in order.
func adoptFrameRefused(stderr string) []string {
	var words []string
	for line := range strings.Lines(stderr) {
		if rest, ok := strings.CutPrefix(line, "refused: "); ok {
			word, _, _ := strings.Cut(rest, ":")
			words = append(words, word)
		}
	}
	return words
}

// TestAdoptUsage: --help says the usage (and space's lists adopt), what of
// the source stays behind and that its git config isn't read; SOURCE or
// SPACE missing (0.9.0's one word too, which is told the new form), 0.9.0's
// flags, a -WHO, an entry for a private or personal space and a flag it
// doesn't take are usage errors (exit 2), said before any wiki is looked at.
func TestAdoptUsage(t *testing.T) {
	code, out, _ := adoptFrameRun(nil, "--help")
	for _, want := range []string{"zonewiki space adopt SOURCE SPACE", "files not committed, other branches, tags", "ident or a sparse checkout", "core.worktree"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("adopt --help: %d %q, want %q in it", code, out, want)
		}
	}
	var said, errs bytes.Buffer
	if code := spaceMain(wiki.NewWiki(), []string{"--help"}, nil, &said, &errs); code != 0 || !strings.Contains(said.String(), "adopt SOURCE NAME") {
		t.Errorf("space --help: %d %q", code, said.String())
	}
	for _, args := range [][]string{
		{}, {"--dry-run"}, {"/s", "dev", "--status"}, {"--abort"}, {"/s", "dev", "-bob", "--dry-run"}, {"/s", "dev", "bob", "--dry-run"},
		{"/s", "dev", "+bob:rules", "--dry-run"}, {"/s", "~/alice/journal", "+bob", "--dry-run"},
		{"--dry-run", "/s", "~/alice/home", "+alice:owns"}, {"/s", "dev", "--dry-run", "--unserved"},
	} {
		if code, out, errs := adoptFrameRun(nil, args...); code != 2 || out != "" || errs == "" {
			t.Errorf("adopt %q: %d %q %q, want a usage error", args, code, out, errs)
		}
	}
	for _, args := range [][]string{{"dev"}, {"dev", "+alice:owns"}} { // 0.9.0's form
		if code, _, errs := adoptFrameRun(nil, args...); code != 2 || !strings.Contains(errs, "zonewiki space adopt SOURCE SPACE [+ENTRY…]") {
			t.Errorf("adopt %q: %d %q, want the new form named", args, code, errs)
		}
	}
}

// TestAdoptDryRunPasses: a dry run of a folder nothing refuses ends
// after its report with exit 0, its summary naming the source, the branch
// and its head, the title and entries taken among the flags, and what isn't
// taken.
func TestAdoptDryRunPasses(t *testing.T) {
	_, getenv := adoptFrameWiki(t)
	code, out, errs := adoptFrameRun(getenv, "--json", "SRC", "dev", "--title", "Dev", "+alice:owns", "--dry-run")
	var s adoptSummary
	if code != 0 || json.Unmarshal([]byte(out), &s) != nil || s.Result != "dry-run" || s.Key != "dev" || s.Branch != "main" || len(s.Head) != 40 || s.Source == "" {
		t.Errorf("adopt --dry-run dev: %d %q %q", code, out, errs)
	}
	code, out, errs = adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run")
	if code != 0 || !strings.Contains(out, "without --dry-run adopts it") ||
		!strings.Contains(out, "Not taken: files not committed there (those git ignores too) or changed by a filter, ident or a sparse checkout alone, other branches, tags.") {
		t.Errorf("adopt --dry-run dev, said: %d %q %q", code, out, errs)
	}
}

// TestAdoptNameRules: each SPACE design-8 4.3 refuses by its names
// alone is refused with the word name (exit 3), and no other: the
// folder isn't read.
func TestAdoptNameRules(t *testing.T) {
	_, getenv := adoptFrameWiki(t)
	for _, key := range []string{"main", "spaces", "groups", "home", "../dev", "dev/", "Dev", "~/alice", "~/alice/index", "~/Alice/journal"} {
		code, _, errs := adoptFrameRun(getenv, "SRC", key, "--dry-run")
		if words := adoptFrameRefused(errs); code != 3 || strings.Join(words, " ") != "name" {
			t.Errorf("adopt %q: %d %q, want the name refused alone", key, code, errs)
		}
	}
	code, _, errs := adoptFrameRun(getenv, "/no/such/folder", "~/alice/journal", "--dry-run")
	if words := adoptFrameRefused(errs); code != 3 || strings.Join(words, " ") != "folder" {
		t.Errorf("adopt ~/alice/journal (no such folder): %d %q, want the folder refused", code, errs)
	}
}

// TestAdoptRefusesFormatJournal: A0 refuses with the word format a wiki
// below format 4, one whose format file can't be read, and one whose
// change of format didn't finish; with the word store a
// folder holding a SQLite wiki, and one an import didn't finish in.
func TestAdoptRefusesFormatJournal(t *testing.T) {
	for name, c := range map[string]struct{ rel, text, word string }{
		"format 3":         {store.FormatFileName, "3\n", "format"},
		"format unread":    {store.FormatFileName, "four\n", "format"},
		"format's journal": {".zone/format-journal.json", `{"step":"stage"}`, "format"},
		"stage left":       {".zone/format-stage/x", "", "format"},
		"sqlite":           {"wiki.db", "", "store"},
		"import cut off":   {store.ImportDirName + "/x", "", "store"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, getenv := adoptFrameWiki(t)
			adoptFrameWrite(t, dir, c.rel, c.text)
			code, _, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run")
			if words := adoptFrameRefused(errs); code != 3 || strings.Join(words, " ") != c.word {
				t.Errorf("adopt dev: %d %q, want %s refused alone", code, errs, c.word)
			}
		})
	}
}

// TestAdoptRefusesANewerFormat: on a wiki in a format a newer Zonewiki
// wrote, a dry run and a real one are refused with the word format in the
// newer format's words, not as one below 4 that Zonewiki 0.9 changes,
// and what an adopt left there is neither finished nor removed.
func TestAdoptRefusesANewerFormat(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	adoptFrameWrite(t, dir, store.FormatFileName, "5\n")
	adoptFrameWrite(t, dir, ".zone/tmp/adopt-1/x", "x")
	before := adoptStageSnapshot(t, dir)
	for _, args := range [][]string{{"SRC", "dev", "+alice:owns", "--dry-run"}, {"SRC", "dev", "+alice:owns"}} {
		code, _, errs := adoptFrameRun(getenv, args...)
		if code != 3 || strings.Join(adoptFrameRefused(errs), " ") != "format" || !strings.Contains(errs, "format 5 ("+store.FormatFileName+"), which a newer Zonewiki wrote") ||
			strings.Contains(errs, "zonewiki format") {
			t.Errorf("adopt %q: %d %q, want the newer format refused", args, code, errs)
		}
	}
	adoptFrameSame(t, before, adoptStageSnapshot(t, dir))
}

// TestAdoptRefusesWhileAnotherHoldsLock: while another holds adopt's
// lock, a dry run and a real one are each refused at once
// ("another adopt runs", exit 3), and run once it is free.
func TestAdoptRefusesWhileAnotherHoldsLock(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	unlock, err := store.LockFile(store.AdoptLockPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"SRC", "dev", "+alice:owns", "--dry-run"}, {"SRC", "dev", "+alice:owns"}} {
		if code, _, errs := adoptFrameRun(getenv, args...); code != 3 || !strings.Contains(errs, "refused: running: another adopt or a start runs") {
			t.Errorf("adopt %q while another runs: %d %q", args, code, errs)
		}
	}
	unlock()
	for _, args := range [][]string{{"SRC", "dev", "+alice:owns", "--dry-run"}, {"SRC", "dev", "+alice:owns"}} {
		if code, _, errs := adoptFrameRun(getenv, args...); code != 0 {
			t.Errorf("adopt %q once the lock is free: %d %q", args, code, errs)
		}
	}
}

// TestAdoptRefusesBeside090sJournal: while 0.9.0's journal of an adopt it
// was cut off in is there, whole or damaged, no adopt runs, dry or real
// (format, exit 3), and nothing is changed.
func TestAdoptRefusesBeside090sJournal(t *testing.T) {
	for _, journal := range []string{"{", `{"key":"garden","step":"switch"}`} {
		dir, getenv := adoptFrameWiki(t)
		adoptFrameWrite(t, dir, ".zone/adopt.json", journal)
		before := adoptStageSnapshot(t, dir)
		for _, args := range [][]string{{"SRC", "dev", "+alice:owns", "--dry-run"}, {"SRC", "dev", "+alice:owns"}} {
			if code, _, errs := adoptFrameRun(getenv, args...); code != 3 || strings.Join(adoptFrameRefused(errs), " ") != "format" || !strings.Contains(errs, "with Zonewiki 0.9.0") {
				t.Errorf("adopt %q beside %q: %d %q", args, journal, code, errs)
			}
		}
		adoptFrameSame(t, before, adoptStageSnapshot(t, dir))
	}
}

// TestAdoptWikiRefusedBeforeLock: on a wiki adopt can't run in (no
// format file, format 3) a dry run and a real one are refused
// with the word format alone (exit 3), --json writing the refused summary, before adopt's lock: no .zone/adopt.lock is made.
func TestAdoptWikiRefusedBeforeLock(t *testing.T) {
	for name, format := range map[string]string{"no format file": "", "format 3": "3\n"} {
		t.Run(name, func(t *testing.T) {
			dir, getenv := adoptFrameWiki(t)
			if format == "" {
				if err := os.Remove(filepath.Join(dir, store.FormatFileName)); err != nil {
					t.Fatal(err)
				}
			} else {
				adoptFrameWrite(t, dir, store.FormatFileName, format)
			}
			for _, args := range [][]string{{"SRC", "dev", "+alice:owns", "--dry-run"}, {"SRC", "dev", "+alice:owns"}} {
				if code, _, errs := adoptFrameRun(getenv, args...); code != 3 || strings.Join(adoptFrameRefused(errs), " ") != "format" {
					t.Errorf("adopt %q: %d %q, want format refused alone", args, code, errs)
				}
			}
			code, out, _ := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--json")
			var s adoptSummary
			if code != 3 || json.Unmarshal([]byte(out), &s) != nil || s.Result != "refused" || len(s.Refused) != 1 || s.Refused[0].Word != "format" {
				t.Errorf("adopt --json: %d %q, want the refused summary", code, out)
			}
			if _, err := os.Lstat(store.AdoptLockPath(dir)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("adopt's lock is there (%v), want none made", err)
			}
		})
	}
}

// TestAdoptLockRefusedJSON: with --json, a dry run and a real one refused
// for another adopt's lock write the refused summary, its word running.
func TestAdoptLockRefusedJSON(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	unlock, err := store.LockFile(store.AdoptLockPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	for _, args := range [][]string{{"SRC", "dev", "+alice:owns", "--dry-run", "--json"}, {"SRC", "dev", "+alice:owns", "--json"}} {
		code, out, _ := adoptFrameRun(getenv, args...)
		var s adoptSummary
		if code != 3 || json.Unmarshal([]byte(out), &s) != nil || s.Result != "refused" || len(s.Refused) != 1 || s.Refused[0].Word != "running" {
			t.Errorf("adopt %q while another runs: %d %q, want the refused summary", args, code, out)
		}
	}
}

// TestAdoptLockUnhadRefuses: a lock that can't be taken for another
// reason than its holder (a folder in the lock file's place) refuses
// with the word running, never runs unlocked.
func TestAdoptLockUnhadRefuses(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	if err := os.Mkdir(store.AdoptLockPath(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"SRC", "dev", "+alice:owns", "--dry-run"}, {"SRC", "dev", "+alice:owns"}} {
		if code, _, errs := adoptFrameRun(getenv, args...); code != 3 || !strings.Contains(errs, "refused: running: adopt's lock") || !strings.Contains(errs, "can't be had") {
			t.Errorf("adopt %q with a folder for its lock: %d %q", args, code, errs)
		}
	}
}

// TestAdoptRefusesTakenName: A1's registry rows run from the command: a
// key that names a space already (its file) is refused with the word
// taken, and settings that can't be read refuse (with store) rather than
// pass the name.
func TestAdoptRefusesTakenName(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	adoptFrameWrite(t, dir, ".zone/spaces/dev", "members = alice:owns\n")
	if code, _, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run"); code != 3 || !slices.Contains(adoptFrameRefused(errs), "taken") {
		t.Errorf("adopt dev (its file there): %d %q, want taken", code, errs)
	}
	adoptFrameWrite(t, dir, ".zone/config", "[user\n")
	if code, _, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run"); code != 3 || !slices.Contains(adoptFrameRefused(errs), "store") {
		t.Errorf("adopt dev (settings unreadable): %d %q, want store", code, errs)
	}
}

// TestExistingFolderRefusesGit: space add --existing-folder refuses a
// folder that holds a repository Zonewiki didn't make, naming space
// adopt, and writes no space's file (check S4).
func TestExistingFolderRefusesGit(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	if err := os.CopyFS(filepath.Join(dir, "dev"), os.DirFS(adoptFrameSource(dir))); err != nil {
		t.Fatal(err)
	}
	code, errs := adoptFrameSpaceAdd(getenv, "dev", "--existing-folder", "+alice:owns")
	if code == 0 || !strings.Contains(errs, "zonewiki space adopt THAT-FOLDER dev") {
		t.Errorf("space add dev --existing-folder over a .git: %d %q, want space adopt named", code, errs)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".zone/spaces/dev")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("dev's space file written: %v", err)
	}
}

// adoptFrameWrite writes text to rel in dir, its folders made.
func adoptFrameWrite(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// adoptFrameGit runs git in dir, without its automatic maintenance: after
// a commit, git 2.56's default maintenance strategy (geometric) runs tasks
// that take objects/maintenance.lock, there or gone a moment later, which
// made a snapshot of the wiki differ.
func adoptFrameGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	pre := []string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@x", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}
	if out, err := exec.Command("git", append(pre, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// adoptFrameCommitAll commits everything in dir.
func adoptFrameCommitAll(t *testing.T, dir string) {
	t.Helper()
	adoptFrameGit(t, dir, "add", "-A")
	adoptFrameGit(t, dir, "commit", "-q", "-m", "x")
}

// adoptFrameSame fails where after differs from before, naming each.
func adoptFrameSame(t *testing.T, before, after map[string]string) {
	t.Helper()
	for p, was := range before {
		if after[p] != was {
			t.Errorf("%s changed: %q, now %q", p, was, after[p])
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Errorf("%s is new", p)
		}
	}
}
