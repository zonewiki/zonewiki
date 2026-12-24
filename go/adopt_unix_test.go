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
	"zonewiki/internal/adopt"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// adoptFrameCommit: a commit id, for a journal a test writes.
const adoptFrameCommit = "0123456789abcdef0123456789abcdef01234567"

// adoptFrameWiki: a stopped wiki in format 4 with the folder dev, a
// repository git made (on main, one commit of a page); its folder and
// environment.
func adoptFrameWiki(t *testing.T) (string, func(string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	for rel, text := range map[string]string{store.FormatFileName: "4\n", ".zone/spaces/main": "", ".zone/config": "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n[user bob]\npassword = " + people.HashPassword("bob-pw") + "\n", "dev/page.md": "# A page\n"} {
		formatFrameWrite(t, dir, rel, text)
	}
	dev := filepath.Join(dir, "dev")
	formatFrameGit(t, dev, "init", "-q", "-b", "main")
	formatFrameCommit(t, dev)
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

// adoptFrameRun runs zonewiki space adopt with args: its exit code,
// stdout and stderr.
func adoptFrameRun(getenv func(string) string, args ...string) (int, string, string) {
	var out, errs bytes.Buffer
	code := spaceMain(wiki.NewWiki(), append([]string{"adopt"}, args...), getenv, &out, &errs)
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

// TestAdoptUsage: --help says the usage (and space's lists adopt);
// FOLDER missing, a flag beside --status or --abort, a -WHO, an entry
// for a private or personal space and a flag it doesn't take are usage
// errors (exit 2), said before any wiki is looked at.
func TestAdoptUsage(t *testing.T) {
	if code, out, _ := adoptFrameRun(nil, "--help"); code != 0 || !strings.Contains(out, "zonewiki space adopt --status [--json]") {
		t.Errorf("adopt --help: %d %q", code, out)
	}
	var out, errs bytes.Buffer
	if code := spaceMain(wiki.NewWiki(), []string{"--help"}, nil, &out, &errs); code != 0 || !strings.Contains(out.String(), "adopt FOLDER") {
		t.Errorf("space --help: %d %q", code, out.String())
	}
	for _, args := range [][]string{
		{}, {"--dry-run"}, {"--status", "dev"}, {"--status", "--dry-run"}, {"--status", "--abort"}, {"--abort", "--json"},
		{"--abort", "dev"}, {"dev", "-bob", "--dry-run"}, {"dev", "bob", "--dry-run"}, {"dev", "+bob:rules", "--dry-run"},
		{"~/alice/journal", "+bob", "--dry-run"}, {"--dry-run", "~/alice/home", "+alice:owns"}, {"dev", "--dry-run", "--unserved"},
	} {
		if code, out, errs := adoptFrameRun(nil, args...); code != 2 || out != "" || errs == "" {
			t.Errorf("adopt %q: %d %q %q, want a usage error", args, code, out, errs)
		}
	}
}

// TestAdoptDryRunPasses: a dry run of a folder nothing refuses ends
// after A6 with exit 0, its summary naming the branch, its head and
// Zonewiki's commit staged on it, the
// title and entries taken among the flags.
func TestAdoptDryRunPasses(t *testing.T) {
	_, getenv := adoptFrameWiki(t)
	code, out, errs := adoptFrameRun(getenv, "--json", "dev", "--title", "Dev", "+alice:owns", "--dry-run")
	var s adoptSummary
	if code != 0 || json.Unmarshal([]byte(out), &s) != nil || s.Result != "dry-run" || s.Key != "dev" || s.Branch != "main" || len(s.Head) != 40 || len(s.Adopted) != 40 {
		t.Errorf("adopt --dry-run dev: %d %q %q", code, out, errs)
	}
	code, out, errs = adoptFrameRun(getenv, "dev", "+alice:owns", "--dry-run")
	if code != 0 || strings.Contains(out+errs, "later release") || !strings.Contains(out, "without --dry-run adopts it") {
		t.Errorf("adopt --dry-run dev, said: %d %q %q", code, out, errs)
	}
}

// TestAdoptNameRules: each FOLDER design-8 4.3 refuses by its names
// alone is refused with the word name (exit 3), and no other: the
// folder isn't read.
func TestAdoptNameRules(t *testing.T) {
	_, getenv := adoptFrameWiki(t)
	for _, key := range []string{"main", "spaces", "groups", "home", "../dev", "dev/", "Dev", "~/alice", "~/alice/index", "~/Alice/journal"} {
		code, _, errs := adoptFrameRun(getenv, key, "--dry-run")
		if words := adoptFrameRefused(errs); code != 3 || strings.Join(words, " ") != "name" {
			t.Errorf("adopt %q: %d %q, want the name refused alone", key, code, errs)
		}
	}
	code, _, errs := adoptFrameRun(getenv, "~/alice/journal", "--dry-run")
	if words := adoptFrameRefused(errs); code != 3 || strings.Join(words, " ") != "folder" {
		t.Errorf("adopt ~/alice/journal (no such folder): %d %q, want the folder refused", code, errs)
	}
}

// TestAdoptRefusesFormatJournal: A0 refuses with the word format a wiki
// below format 4, one with a format's journal, one whose format file
// can't be read, and one with a format cut off; with the word store a
// folder holding a SQLite wiki, and one an import didn't finish in.
func TestAdoptRefusesFormatJournal(t *testing.T) {
	for name, c := range map[string]struct{ rel, text, word string }{
		"format 3":         {store.FormatFileName, "3\n", "format"},
		"format unread":    {store.FormatFileName, "four\n", "format"},
		"format's journal": {".zone/" + store.FormatJournalName, `{"step":"stage"}`, "format"},
		"stage left":       {".zone/" + store.FormatStageDirName + "/x", "", "format"},
		"sqlite":           {"wiki.db", "", "store"},
		"import cut off":   {store.ImportDirName + "/x", "", "store"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, getenv := adoptFrameWiki(t)
			formatFrameWrite(t, dir, c.rel, c.text)
			code, _, errs := adoptFrameRun(getenv, "dev", "+alice:owns", "--dry-run")
			if words := adoptFrameRefused(errs); code != 3 || strings.Join(words, " ") != c.word {
				t.Errorf("adopt dev: %d %q, want %s refused alone", code, errs, c.word)
			}
		})
	}
}

// TestAdoptRefusesANewerFormat: on a wiki in a format a newer Zonewiki
// wrote, a dry run, --status and --abort are refused with the word
// format in the newer format's words, not as one below 4 that zonewiki
// format takes on, and --abort removes nothing (adopt's journal and a
// stage there kept).
func TestAdoptRefusesANewerFormat(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	formatFrameWrite(t, dir, store.FormatFileName, "5\n")
	formatFrameWrite(t, dir, ".zone/"+adopt.JournalName, `{"key":"dev","step":"stage"}`)
	formatFrameWrite(t, dir, ".zone/adopt/1/x", "x")
	before := adoptStageSnapshot(t, dir)
	for _, args := range [][]string{{"dev", "--dry-run"}, {"--status"}, {"--abort"}} {
		code, _, errs := adoptFrameRun(getenv, args...)
		if code != 3 || strings.Join(adoptFrameRefused(errs), " ") != "format" || !strings.Contains(errs, "format 5, which a newer Zonewiki wrote") ||
			strings.Contains(errs, "zonewiki format") {
			t.Errorf("adopt %q: %d %q, want the newer format refused", args, code, errs)
		}
	}
	formatFrameSame(t, before, adoptStageSnapshot(t, dir))
}

// TestAdoptRefusesWhileAnotherHoldsLock: while another holds adopt's
// lock, a dry run, --status and --abort are each refused at once
// ("another adopt runs", exit 3), and run once it is free.
func TestAdoptRefusesWhileAnotherHoldsLock(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	unlock, err := store.LockFile(store.AdoptLockPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"dev", "+alice:owns", "--dry-run"}, {"--status"}, {"--abort"}} {
		if code, _, errs := adoptFrameRun(getenv, args...); code != 3 || !strings.Contains(errs, "refused: running: another adopt, a format or a start runs") {
			t.Errorf("adopt %q while another runs: %d %q", args, code, errs)
		}
	}
	unlock()
	for _, args := range [][]string{{"dev", "+alice:owns", "--dry-run"}, {"--status"}, {"--abort"}} {
		if code, _, errs := adoptFrameRun(getenv, args...); code != 0 {
			t.Errorf("adopt %q once the lock is free: %d %q", args, code, errs)
		}
	}
}

// TestAdoptDamagedJournalRefuses: a journal that can't be read is never
// "no adopt": a dry run and --abort refuse it (format, exit 3), --status
// says it (exit 1); a whole journal of another adopt refuses a dry run.
func TestAdoptDamagedJournalRefuses(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	formatFrameWrite(t, dir, ".zone/"+adopt.JournalName, "{")
	for _, args := range [][]string{{"dev", "+alice:owns", "--dry-run"}, {"--abort"}} {
		// A dry run's registry rows read the journal too (F2): "taken" after
		// "format"; --abort returns before them, format alone.
		want := "format taken"
		if args[0] == "--abort" {
			want = "format"
		}
		if code, _, errs := adoptFrameRun(getenv, args...); code != 3 || strings.Join(adoptFrameRefused(errs), " ") != want {
			t.Errorf("adopt %q beside a damaged journal: %d %q", args, code, errs)
		}
	}
	if code, out, errs := adoptFrameRun(getenv, "--status"); code != 1 || out != "" || !strings.Contains(errs, "can't be read") {
		t.Errorf("adopt --status beside a damaged journal: %d %q %q", code, out, errs)
	}
	if err := adopt.WriteJournal(dir, adopt.Journal{Key: "garden", Folder: "garden", N: 1, Step: adopt.JournalStage, At: 1, Branch: "main"}); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := adoptFrameRun(getenv, "dev", "+alice:owns", "--dry-run"); code != 3 || !strings.Contains(errs, "refused: format: an adopt of garden was cut off") {
		t.Errorf("adopt dev beside garden's journal: %d %q", code, errs)
	}
}

// TestAdoptStatusNone: --status says no adopt was cut off (exit 0, the
// journal none with --json), and by a journal its step: stage exit 4,
// switch exit 5, which --abort refuses (its stage --abort removes:
// TestAdoptAbortRemovesStage).
func TestAdoptStatusNone(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	if code, out, _ := adoptFrameRun(getenv, "--status", "--json"); code != 0 || out != `{"journal":"none","key":""}`+"\n" {
		t.Errorf("adopt --status --json: %d %q", code, out)
	}
	if code, out, _ := adoptFrameRun(getenv, "--status"); code != 0 || out != "no adopt was cut off\n" {
		t.Errorf("adopt --status: %d %q", code, out)
	}
	j := adopt.Journal{Key: "garden", Folder: "garden", N: 1, Step: adopt.JournalStage, At: 1, Branch: "main"}
	for step, want := range map[string]int{adopt.JournalStage: 4, adopt.JournalSwitch: 5} {
		j.Step, j.Head, j.Adopted, j.Archive = step, "", "", "" // the map's order is random: a stage after the switch has none of these
		if step == adopt.JournalSwitch {
			j.Head, j.Adopted, j.Archive = adoptFrameCommit, adoptFrameCommit, ".zone/archive/adopted/garden-1"
		}
		if err := adopt.WriteJournal(dir, j); err != nil {
			t.Fatal(err)
		}
		if code, out, _ := adoptFrameRun(getenv, "--status", "--json"); code != want || out != `{"journal":"`+step+`","key":"garden"}`+"\n" {
			t.Errorf("adopt --status --json in the %s: %d %q, want %d", step, code, out, want)
		}
		if code, _, errs := adoptFrameRun(getenv, "--abort"); step == adopt.JournalSwitch && (code != 3 || !strings.Contains(errs, "refused: format: the adopt of garden was cut off in its "+step)) {
			t.Errorf("adopt --abort in the %s: %d %q", step, code, errs)
		}
	}
}

// TestAdoptWikiRefusedBeforeLock: on a wiki adopt can't run in (no
// format file, format 3) a dry run, --status and --abort are refused
// with the word format alone (exit 3), --status --json writing the
// refused summary, before adopt's lock: no .zone/adopt.lock is made.
func TestAdoptWikiRefusedBeforeLock(t *testing.T) {
	for name, format := range map[string]string{"no format file": "", "format 3": "3\n"} {
		t.Run(name, func(t *testing.T) {
			dir, getenv := adoptFrameWiki(t)
			if format == "" {
				if err := os.Remove(filepath.Join(dir, store.FormatFileName)); err != nil {
					t.Fatal(err)
				}
			} else {
				formatFrameWrite(t, dir, store.FormatFileName, format)
			}
			for _, args := range [][]string{{"dev", "+alice:owns", "--dry-run"}, {"--status"}, {"--abort"}} {
				if code, _, errs := adoptFrameRun(getenv, args...); code != 3 || strings.Join(adoptFrameRefused(errs), " ") != "format" {
					t.Errorf("adopt %q: %d %q, want format refused alone", args, code, errs)
				}
			}
			code, out, _ := adoptFrameRun(getenv, "--status", "--json")
			var s adoptSummary
			if code != 3 || json.Unmarshal([]byte(out), &s) != nil || s.Result != "refused" || len(s.Refused) != 1 || s.Refused[0].Word != "format" {
				t.Errorf("adopt --status --json: %d %q, want the refused summary", code, out)
			}
			if _, err := os.Lstat(store.AdoptLockPath(dir)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("adopt's lock is there (%v), want none made", err)
			}
		})
	}
}

// TestAdoptLockRefusedJSON: with --json, a dry run and --status refused
// for another adopt's lock write the refused summary, its word running.
func TestAdoptLockRefusedJSON(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	unlock, err := store.LockFile(store.AdoptLockPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	for _, args := range [][]string{{"dev", "+alice:owns", "--dry-run", "--json"}, {"--status", "--json"}} {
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
	for _, args := range [][]string{{"dev", "+alice:owns", "--dry-run"}, {"--status"}, {"--abort"}} {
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
	formatFrameWrite(t, dir, ".zone/spaces/dev", "members = alice:owns\n")
	if code, _, errs := adoptFrameRun(getenv, "dev", "+alice:owns", "--dry-run"); code != 3 || !slices.Contains(adoptFrameRefused(errs), "taken") {
		t.Errorf("adopt dev (its file there): %d %q, want taken", code, errs)
	}
	formatFrameWrite(t, dir, ".zone/config", "[user\n")
	if code, _, errs := adoptFrameRun(getenv, "dev", "+alice:owns", "--dry-run"); code != 3 || !slices.Contains(adoptFrameRefused(errs), "store") {
		t.Errorf("adopt dev (settings unreadable): %d %q, want store", code, errs)
	}
}

// TestExistingFolderRefusesGit: space add --existing-folder refuses a
// folder that holds a repository Zonewiki didn't make, naming space
// adopt, and writes no space's file (check S4).
func TestExistingFolderRefusesGit(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	code, errs := adoptFrameSpaceAdd(getenv, "dev", "--existing-folder", "+alice:owns")
	if code == 0 || !strings.Contains(errs, "zonewiki space adopt dev") {
		t.Errorf("space add dev --existing-folder over a .git: %d %q, want space adopt named", code, errs)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".zone/spaces/dev")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("dev's space file written: %v", err)
	}
}
