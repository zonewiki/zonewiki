//go:build unix

package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/store"
)

// refusedDoors: the ways into a wiki's folder, each as its command line
// ("": the start; FILE: a file beside the folder, which is no archive).
var refusedDoors = []string{"", "--init", "config check", "config set notice X", "user list", "user add alice", "group list",
	"space list", "space add dev +alice:owns", "space adopt /nowhere/notes dev +alice:owns", "export", "import FILE", "eval FILE"}

// Every way into a wiki's folder this Zonewiki doesn't open, or that
// isn't a wiki yet, says what testdata/refusedfolders-git.txt has: its
// exit code, its words, and, where it refuses, what it left written there.
func TestRefusedFoldersOnGit(t *testing.T) {
	refusedFolders(t, "git")
}

// The same on SQLite (refusedfolders-sqlite.txt).
func TestRefusedFoldersOnSQLite(t *testing.T) {
	if pickStore == nil {
		t.Skip("the git store's build")
	}
	refusedFolders(t, "sqlite")
}

// refusedFolders: the table of every folder (refusedCases) and door
// held to the kept one, by a process per cell: this test binary again, run
// as zonewiki.
func refusedFolders(t *testing.T, kind string) {
	if args := os.Getenv("ZONE_REFUSED_TEST"); args != "" {
		os.Args = append([]string{"zonewiki"}, strings.Fields(args)...)
		if args == "start" {
			os.Args = []string{"zonewiki", "--addr", "127.0.0.1:0"}
		} else if args == "start --init" {
			os.Args = []string{"zonewiki", "--init", "--addr", "127.0.0.1:0"}
		}
		flag.CommandLine = flag.NewFlagSet("zonewiki", flag.ExitOnError)
		main()
		os.Exit(0)
	}
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cases := refusedCases(t, kind)
	said := make([]string, len(cases))
	t.Run("folders", func(t *testing.T) {
		for i, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				said[i] = refusedFolder(t, kind, c)
			})
		}
	})
	got := strings.Join(said, "\n")
	want, err := os.ReadFile(filepath.Join("testdata", "refusedfolders-"+kind+".txt"))
	if err != nil {
		t.Fatalf("%v; the table now:\n%s", err, got)
	}
	if os.Geteuid() != 0 {
		want, _, _ = bytes.Cut(want, []byte("\n# "+refusedOwner))
	}
	if got != string(want) {
		t.Errorf("the refusals changed (- kept, + now):\n%s", refusedDiff(string(want), got))
	}
}

// refusedCase: a folder as make leaves it, made in the empty folder dir,
// which lies in one of its own.
type refusedCase struct {
	name string
	make func(dir string) error
}

// refusedCases: the folders asked, those in format 4 copies of one wiki
// a start of kind's store made.
func refusedCases(t *testing.T, kind string) []refusedCase {
	made := filepath.Join(t.TempDir(), "wiki")
	if err := os.Mkdir(made, 0o777); err != nil {
		t.Fatal(err)
	}
	if code, out := refusedRun(t, kind, made, ""); code != 0 {
		t.Fatalf("no wiki made: %s", out)
	}
	files := func(texts ...string) func(string) error { // rel, text, rel, text …
		return func(dir string) error {
			for i := 0; i < len(texts); i += 2 {
				p := filepath.Join(dir, filepath.FromSlash(texts[i]))
				if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o777), os.WriteFile(p, []byte(texts[i+1]), 0o666)); err != nil {
					return err
				}
			}
			return nil
		}
	}
	git := func(rel string) func(string) error {
		return func(dir string) error {
			return exec.Command("git", "init", "-q", filepath.Join(dir, filepath.FromSlash(rel))).Run()
		}
	}
	all := func(steps ...func(string) error) func(string) error {
		return func(dir string) error {
			for _, step := range steps {
				if err := step(dir); err != nil {
					return err
				}
			}
			return nil
		}
	}
	wiki := func(dir string) error { return os.CopyFS(dir, os.DirFS(made)) }
	older := func(format string) func(string) error {
		held := files(".zone/secret_key", "k", store.OldFormatFileName, format+"\n")
		if kind != "git" { // no page and no .git, which SQLite refuses before it reads the format
			return held
		}
		return all(held, files("a.md", "# A\n"), git("."))
	}
	journal := files(".zone/format-journal.json", `{"step":"switch"}`)
	move := files(".zone/spaces-move.json", "{}")
	cases := []refusedCase{
		{"new, empty", files()},
		{"new, inside another repository", git("..")},
		{"new, inside another repository that ignores it", all(git(".."), files("../.gitignore", "wiki/\n"))},
		{"new, its settings not read", files(".zone/config", "[nonsense\n")},
		{"new, a setting refused", files(".zone/config", "timezone = Nowhere/None\n")},
		{"files", files("a.md", "# A\n")},
		{"a repository's checkout", all(files("a.md", "# A\n"), git("."))},
		{"no format file, served before", files("a.md", "# A\n", ".zone/secret_key", "k")},
		{"format 1", older("1")},
		{"format 2", older("2")},
		{"format 3", older("3")},
		{"format 4", wiki},
		{"format 4, not named, its main/ not made yet", files(store.FormatFileName, "4 unnamed\n")},
		{"format 5", files(store.FormatFileName, "5\n")},
		{"format unread", files(store.FormatFileName, "four\n")},
		{"a change of format's journal alone", journal},
		{"a change of format's stage alone", files(".zone/format-stage/new/main/a.md", "# A\n")},
		{"format 3, its change staging", all(older("3"), files(".zone/format-journal.json", `{"step":"stage"}`, ".zone/format-stage/new/main/a.md", "# A\n"))},
		{"format 3, the switch cut off", all(older("3"), journal)},
		{"format 4, the switch cut off", all(wiki, journal)},
		{"format 4, the stage left, the journal lost", all(wiki, files(".zone/format-stage/new/main/a.md", "# A\n"))},
		{"format 4, an adopt cut off", all(wiki, files(".zone/adopt.json", "{}"))},
		{"new, a move cut off", move},
		{"format 1, a move cut off", all(older("1"), move)},
		{"format 2, a move cut off", all(older("2"), move)},
		{"format 3, a move cut off", all(older("3"), move)},
		{"format 4, a move cut off", all(wiki, move)},
		{"format 5, a move cut off", all(files(store.FormatFileName, "5\n"), move)},
		{"format 3, the switch and a move cut off", all(older("3"), journal, move)},
		{"format 4, its format file lost", all(wiki, func(dir string) error { return os.Remove(filepath.Join(dir, store.FormatFileName)) })},
		{"an import cut off", files(store.ImportDirName+"/x", "")},
		{"format 3, an import cut off", all(older("3"), files(store.ImportDirName+"/x", ""))},
		{"an import and a move cut off", all(files(store.ImportDirName+"/x", ""), move)},
	}
	if kind == "git" && os.Geteuid() == 0 { // else no folder can be given away (refusedFolders); SQLite asks no owner
		cases = append(cases, refusedCase{refusedOwner, func(dir string) error { return os.Lchown(dir, 54321, -1) }})
	}
	return cases
}

// refusedOwner: the case only root can make, last in the table, asked at
// refusedOwnerDoors alone: the others don't look at the owner, and whether
// they may write there is the system's.
const refusedOwner = "new, another user's"

var refusedOwnerDoors = []string{"", "--init", "export", "import FILE"}

// refusedFolder: what each door says of the folder c, one paragraph for the
// doors that say the same.
func refusedFolder(t *testing.T, kind string, c refusedCase) string {
	var order []string
	doors := map[string][]string{}
	asked := refusedDoors
	if c.name == refusedOwner {
		asked = refusedOwnerDoors
	}
	for _, door := range asked {
		dir := filepath.Join(t.TempDir(), "wiki")
		if err := os.Mkdir(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := c.make(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(dir), "FILE"), []byte("[]"), 0o666); err != nil {
			t.Fatal(err)
		}
		before := refusedSnapshot(t, dir)
		code, words := refusedRun(t, kind, dir, door)
		said := "goes on\n"
		if code != 0 {
			said = fmt.Sprintf("exit %d, writes %s\n", code, refusedWrote(before, refusedSnapshot(t, dir)))
		}
		quiet := []string{"--init", "config check", "export", "eval FILE"} // long, or not the folder's
		if code != 0 || !slices.Contains(quiet, door) {
			said += refusedPlain(words, dir)
		}
		if doors[said] == nil {
			order = append(order, said)
		}
		doors[said] = append(doors[said], strings.TrimSpace("zonewiki "+door))
	}
	out := "# " + c.name + "\n"
	for _, said := range order {
		out += strings.Join(doors[said], ", ") + ": " + said
	}
	return out
}

// refusedRun: zonewiki run with door's words on the folder dir; its exit
// code and what it said, a start stopped once it listens (0, no words).
func refusedRun(t *testing.T, kind, dir, door string) (int, string) {
	t.Helper()
	args := strings.ReplaceAll(door, "FILE", filepath.Join(filepath.Dir(dir), "FILE"))
	starts := door == "" || door == "--init"
	if starts {
		args = strings.TrimSpace("start " + door)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRefusedFoldersOnGit$")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(), "ZONE_DATA=" + dir, "ZONE_STORE=" + kind, "ZONE_REFUSED_TEST=" + args}
	cmd.Dir = filepath.Dir(dir) // where an export writes its file
	cmd.Stdin = strings.NewReader("s3cret-pw\ns3cret-pw\n")
	var errs strings.Builder
	cmd.Stderr = &errs
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stuck := time.AfterFunc(2*time.Minute, func() { _ = cmd.Process.Kill() })
	defer stuck.Stop()
	var words strings.Builder
	listens := false
	for lines := bufio.NewReader(out); err == nil; {
		var line string
		line, err = lines.ReadString('\n') // no Scanner: an archive's lines are long
		if starts && strings.Contains(line, " listening on ") {
			listens = true
			_ = cmd.Process.Kill()
		}
		words.WriteString(line)
	}
	_ = cmd.Wait()
	if listens {
		return 0, ""
	}
	// what a test binary built with -cover adds of its own as it exits
	said := strings.ReplaceAll(errs.String(), "warning: GOCOVERDIR not set, no coverage data emitted\n", "")
	return cmd.ProcessState.ExitCode(), words.String() + said
}

// refusedSnapshot: every file, folder and link in dir with what it holds.
func refusedSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	held := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if held[rel] = d.Type().String(); d.Type().IsRegular() {
			b, err := os.ReadFile(p)
			held[rel] = "file " + string(b)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return held
}

// refusedWrote: the paths that differ between two snapshots, A-Z, or nothing.
func refusedWrote(before, after map[string]string) string {
	all := maps.Clone(before)
	maps.Copy(all, after)
	var wrote []string
	for _, rel := range slices.Sorted(maps.Keys(all)) {
		if was, had := before[rel]; !had || after[rel] != was {
			wrote = append(wrote, rel)
		}
	}
	if len(wrote) == 0 {
		return "nothing"
	}
	return strings.Join(wrote, " ")
}

var (
	refusedTime = regexp.MustCompile(`(?m)^\d{4}[-/]\d\d[-/]\d\d[ T]\d\d:\d\d:\d\d\S* `)
	refusedWho  = regexp.MustCompile(`(?m)^(Zonewiki|zonewiki \w+): `)
	refusedUID  = regexp.MustCompile(`uid \d+`)
)

// refusedPlain: words as the table keeps them, indented: the folder and
// the one it lies in named DIR and OUTER, no user's number or time of day,
// nor the command that speaks, so the doors that say the same are one.
func refusedPlain(words, dir string) string {
	words = strings.NewReplacer(dir, "DIR", filepath.Dir(dir), "OUTER", "("+store.Version+")", "(VERSION)").Replace(words)
	words = refusedUID.ReplaceAllString(refusedTime.ReplaceAllString(words, ""), "uid N")
	words = refusedWho.ReplaceAllString(words, "")
	out := ""
	for line := range strings.Lines(words) {
		if line = strings.TrimRight(line, " \n"); line != "" {
			out += "    " + line + "\n"
		}
	}
	return out
}

// refusedDiff: the folders of the table that differ, each as kept and as now.
func refusedDiff(want, got string) string {
	was, now := strings.Split("\n"+want, "\n# "), strings.Split("\n"+got, "\n# ")
	out := ""
	for i := range max(len(was), len(now)) {
		var a, b string
		if i < len(was) {
			a = was[i]
		}
		if i < len(now) {
			b = now[i]
		}
		if a != b {
			out += "- # " + strings.ReplaceAll(a, "\n", "\n- ") + "\n+ # " + strings.ReplaceAll(b, "\n", "\n+ ") + "\n"
		}
	}
	return out
}
