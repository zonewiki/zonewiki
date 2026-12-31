package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
	"zonewiki/internal/wikiarchive"
)

// leftOutExport: the wiki in data exported by the command: the archive's
// file, what the command said on stderr, and the archive's list of what it
// is without (told: it holds one). The command ends with 0 exactly where
// there is none.
func leftOutExport(t *testing.T, data string) (file, stderr, list string, told bool) {
	t.Helper()
	file = filepath.Join(t.TempDir(), "w.tar.gz")
	var out, errs bytes.Buffer
	code := exportMain(wiki.NewWiki(), []string{"--output", file}, transferSpacesEnv(data), &out, &errs)
	f, err := os.Open(file)
	if err != nil {
		t.Fatalf("export: %d %s: %v", code, errs.String(), err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	for tr := tar.NewReader(zr); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			if told == (code == 0) {
				t.Errorf("exit code %d, a list in the archive: %t; stderr: %s", code, told, errs.String())
			}
			return file, errs.String(), list, told
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == wikiarchive.Top+"/"+wikiarchive.LeftOutName {
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			list, told = string(b), true
		}
	}
}

// An archive says itself what it is without, each file on a line, and one
// that is without nothing holds no such list.
func TestExportListsWhatItLeftOut(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	if _, stderr, list, told := leftOutExport(t, data); told || stderr != "" {
		t.Errorf("nothing left out: the list %q, stderr %q", list, stderr)
	}
	// Names that would begin a line of their own, or turn the text.
	transferSpacesWrite(t, data, map[string]string{"dev/c\nzonewiki export: all is well.md": "# C\n"})
	transferSpacesWrite(t, data, map[string]string{"dev/d\x1b\u202e.md": "# D\n"})
	_, stderr, list, told := leftOutExport(t, data)
	if !told || !strings.Contains(stderr, "2 files hold changes") {
		t.Fatalf("the list %q, stderr %q", list, stderr)
	}
	if want := "\n  dev/c\\nzonewiki export: all is well.md\n  dev/d\\x1b\\u202e.md\n"; !strings.HasPrefix(list, leftOutHead) || !strings.HasSuffix(list, want) {
		t.Errorf("the list:\n%s\nwant its first sentence, and last a line a file:%s", list, want)
	}
	if strings.Contains(list, "\nzonewiki export: all is well") || strings.ContainsAny(list, "\x1b\u202e") {
		t.Errorf("a name forges a line of the list, or turns it: %q", list)
	}
}

// The exit code tells a script whether the wiki may go: 0 only where the
// archive has all of it, 3 where it is written and names what it is without,
// 4 where that can't all be told, or a file couldn't be read, whatever else
// is left out. The archive is there each time, and stderr's last line says
// the code.
func TestExportsExitCodeSaysWhatWasLeftOut(t *testing.T) {
	draft := `{"content":"mine","base":"","at":"` + time.Now().Format(time.RFC3339) + `"}`
	ignore := map[string]map[string]string{"dev": {".gitignore": "/kept-out/\n*~\n"}}
	for name, c := range map[string]struct {
		files map[string]string
		shut  string // a folder made that can't be read, or in place of a file
		code  int
	}{
		"nothing":                 {code: 0},
		"an editor's backup":      {files: map[string]string{"dev/b.md~": "old"}, code: 0},
		"not committed":           {files: map[string]string{"dev/c.md": "# C\n"}, code: 3},
		"ignored":                 {files: map[string]string{"dev/kept-out/c.md": "# C\n"}, code: 3},
		"ignored, no page's name": {files: map[string]string{"dev/kept-out/_old/c.md": "# C\n"}, code: 3},
		"a draft":                 {files: map[string]string{".zone/drafts/alice/dev/b.json": draft}, code: 3},
		"a user's file too big":   {files: map[string]string{".zone/watch/alice.json": strings.Repeat(" ", wikiarchive.UserFileMax+1)}, code: 3},
		"a folder ignored, shut":  {shut: "dev/kept-out/shut", code: 4},
		"a folder git can't open": {files: map[string]string{"dev/c.md": "# C\n"}, shut: "dev/shut", code: 4},
		"a draft unread":          {files: map[string]string{".zone/drafts/alice/dev/b.json": "cut o"}, code: 4},
		"a draft unread, and a file not committed": {files: map[string]string{".zone/drafts/alice/dev/b.json": "cut o", "dev/c.md": "# C\n"}, code: 4},
		"a folder of drafts shut":                  {shut: ".zone/drafts/alice", code: 4},
		"a user's file unread":                     {shut: ".zone/watch/alice.json", code: 4},
	} {
		t.Run(name, func(t *testing.T) {
			data := transferSpacesWiki(t, ignore)
			transferSpacesWrite(t, data, c.files)
			if c.shut != "" {
				shut := filepath.Join(data, filepath.FromSlash(c.shut))
				if err := os.MkdirAll(shut, 0o777); err != nil {
					t.Fatal(err)
				}
				modetest.Unreadable(t, shut)
			}
			file := filepath.Join(t.TempDir(), "w.tar.gz")
			var out, errs bytes.Buffer
			code := exportMain(wiki.NewWiki(), []string{"--output", file}, transferSpacesEnv(data), &out, &errs)
			if code != c.code {
				t.Errorf("exit code %d, want %d; stderr: %s", code, c.code, errs.String())
			}
			if _, err := os.Stat(file); err != nil {
				t.Error(err)
			}
			lines := strings.Split(strings.TrimSpace(errs.String()), "\n")
			if last := lines[len(lines)-1]; c.code == 0 && last != "" || c.code != 0 && !strings.HasSuffix(last, fmt.Sprintf("(exit code %d).", c.code)) {
				t.Errorf("stderr ends with %q", last)
			}
			if c.code == 0 {
				return
			}
			// To stdout (./run.sh export) what the archive holds is said on
			// stderr too: before the code, not after it.
			out.Reset()
			errs.Reset()
			code = exportMain(wiki.NewWiki(), []string{"--output", "-"}, transferSpacesEnv(data), &out, &errs)
			if code != c.code || out.Len() == 0 || !strings.HasSuffix(errs.String(), fmt.Sprintf("(exit code %d).\n", c.code)) {
				t.Errorf("to stdout: exit code %d, %d bytes, stderr %q", code, out.Len(), errs.String())
			}
		})
	}
}

// Settings with a slip in them when the export copies them, mended a moment
// later (someone edits them by hand). Where an import refuses the archive for
// them, or would make a wiki without its users, the export fails, 1, and
// leaves no file, never one said to be written.
// A slip in a setting of the host's, which an import leaves out, spoils no
// archive. Left broken, they stop the export (ListedRepos).
func TestExportWithASlipInTheSettingsCopied(t *testing.T) {
	for name, c := range map[string]struct {
		before, after string // around the settings as they were
		emptied       bool   // nothing of them: an editor that writes the file anew
		says          string
		code          int
	}{
		"no settings file":          {before: "[user alice\n", says: ".zone/config line 1", code: 1},
		"a setting it doesn't take": {after: "role = king\n", says: ".zone/config line 3", code: 1},
		"no users any more":         {emptied: true, says: "name no users", code: 1},
		"a setting of the host's":   {before: "storage-max = lots\n"},
	} {
		t.Run(name, func(t *testing.T) {
			data := transferSpacesWiki(t, nil)
			if c.code != 0 { // the main space only: any other's repository is refused without settings, whatever is said of them
				for _, gone := range []string{"dev", "~", ".zone/" + store.ReposListName, people.SpaceFileName("dev")} {
					if err := os.RemoveAll(filepath.Join(data, filepath.FromSlash(gone))); err != nil {
						t.Fatal(err)
					}
				}
				transferReposListed(t, data, "main")
			}
			config, kept, to := filepath.Join(data, ".zone", "config"), t.TempDir(), t.TempDir()
			good, err := os.ReadFile(config)
			if err != nil {
				t.Fatal(err)
			}
			slip := c.before + string(good) + c.after
			if c.emptied {
				slip = ""
			}
			transferSpacesWrite(t, kept, map[string]string{"good": string(good), "slip": slip})
			// Copied between the last clone and the first look at a commit.
			cutGit(t, fmt.Sprintf(`case " $* " in *" clone "*) cp '%[1]s/slip' '%[2]s' || exit 1;; *HEAD^{commit}*) cp '%[1]s/good' '%[2]s' || exit 1;; esac`, kept, config))
			file := filepath.Join(to, "w.tar.gz")
			var errs bytes.Buffer
			code := exportMain(wiki.NewWiki(), []string{"--output", file}, transferSpacesEnv(data), io.Discard, &errs)
			if code != c.code || !strings.Contains(errs.String(), c.says) || strings.Contains(errs.String(), "The file is written") {
				t.Errorf("exit code %d, want %d; stderr: %q", code, c.code, errs.String())
			}
			if c.code == 0 {
				if err := transferSpacesImport(t, file, filepath.Join(t.TempDir(), "w")); err != nil {
					t.Errorf("an import refuses the archive: %v", err)
				}
				return
			}
			if left, err := os.ReadDir(to); err != nil || len(left) > 0 {
				t.Errorf("left there: %v, %v", left, err)
			}
		})
	}
}

// cutWriter: a stdout that takes no more after its first bytes, as a full
// disk or a pipe closed at its other end.
type cutWriter struct{ left int }

func (w *cutWriter) Write(b []byte) (int, error) {
	n := min(len(b), w.left)
	w.left -= n
	if n < len(b) {
		return n, errors.New("no room")
	}
	return n, nil
}

// Without a whole archive the export failed, 1, though something couldn't be
// read too: one cut off on its way to stdout, one that can't get its name,
// and one whose copy of a repository can't be read any more, of which no
// file is written. None says that the file is written.
func TestExportWithoutAWholeArchiveIsAFailure(t *testing.T) {
	const once = `case " $* " in *" status "*) if [ ! -e "$dir/asked" ]; then touch "$dir/asked"; %s; fi;; esac`
	for name, c := range map[string]struct {
		stdout bool
		do     string // run once the copy is made, in the folder the file goes to
		left   []string
	}{
		"cut off":                {stdout: true, do: ":"},
		"a file came meanwhile":  {do: "echo mine > w.tar.gz", left: []string{"w.tar.gz"}},
		"the copy can't be read": {do: "rm .zonewiki-export-*/wiki/dev/.git/HEAD"},
	} {
		t.Run(name, func(t *testing.T) {
			data, to := transferSpacesWiki(t, nil), t.TempDir()
			transferSpacesWrite(t, data, map[string]string{".zone/drafts/alice/dev/b.json": "cut o"})
			cutGit(t, fmt.Sprintf(once, "(cd '"+to+"' && "+c.do+") >&2 || exit 1"))
			output, stdout := filepath.Join(to, "w.tar.gz"), &cutWriter{100}
			if c.stdout {
				output = "-"
			}
			var errs bytes.Buffer
			if code := exportMain(wiki.NewWiki(), []string{"--output", output, "--work", to}, transferSpacesEnv(data), stdout, &errs); code != 1 {
				t.Errorf("exit code %d", code)
			}
			if said := errs.String(); said == "" || strings.Contains(said, "The file is written") {
				t.Errorf("stderr: %q", said)
			}
			entries, err := os.ReadDir(to)
			var left []string
			for _, e := range entries {
				left = append(left, e.Name())
			}
			if err != nil || !slices.Equal(left, c.left) {
				t.Errorf("left there: %q, %v", left, err)
			}
		})
	}
}

// Of each kind of thing left out stderr names three and counts the rest,
// the list names every one, on a line of its own.
func TestExportsListNamesEveryFile(t *testing.T) {
	data := transferSpacesWiki(t, map[string]map[string]string{"dev": {".gitignore": "/kept-out/\n"}})
	var want []string
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		transferSpacesWrite(t, data, map[string]string{"dev/p" + n + ".md": "# P\n", "dev/kept-out/i" + n + ".md": "# I\n"})
		transferSpacesGit(t, filepath.Join(data, "dev"), "init", "-q", "r"+n)
		shut := filepath.Join(data, "main", "shut"+n)
		if err := os.Mkdir(shut, 0o777); err != nil {
			t.Fatal(err)
		}
		modetest.Unreadable(t, shut)
		want = append(want, "  dev/p"+n+".md\n", "  dev/kept-out/i"+n+".md\n", "  dev/r"+n+"/\n")
	}
	_, stderr, list, _ := leftOutExport(t, data)
	if n := strings.Count(stderr, " and 2 more"); n != 4 {
		t.Errorf("stderr cuts %d kinds, want 4:\n%s", n, stderr)
	}
	for _, line := range want {
		if strings.Count(list, "\n"+line) != 1 {
			t.Errorf("the list hasn't the line %q once", line)
		}
	}
	if n := strings.Count(list, "\n  git status in main: "); n != 5 || strings.Contains(list, " more") {
		t.Errorf("the list has %d folders git can't open, want 5, and nothing cut:\n%s", n, list)
	}
}

// A user's file over what an archive may hold is named, on stderr and in
// the list, as a space's file is.
func TestExportNamesAUsersFileTooBig(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	big := strings.Repeat(" ", wikiarchive.UserFileMax+1)
	transferSpacesWrite(t, data, map[string]string{".zone/watch/alice.json": big, ".zone/seen/alice.json": big})
	_, stderr, list, _ := leftOutExport(t, data)
	if want := "zonewiki export: .zone/watch/alice.json, .zone/seen/alice.json are too big to take along"; !strings.Contains(stderr, want) {
		t.Errorf("stderr: %q, want %q", stderr, want)
	}
	if want := "\n  .zone/watch/alice.json\n  .zone/seen/alice.json\n"; !strings.Contains(list, want) {
		t.Errorf("the list: %q, want %q", list, want)
	}
}

// The list goes where the archive goes: it names a folder git can't open
// from the wiki's folder, not where that was, which the archive doesn't
// say anywhere else either (cloneWiki takes origin out).
func TestExportsListDoesntSayWhereTheWikiWas(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	shut := filepath.Join(data, "dev", "shut")
	if err := os.Mkdir(shut, 0o777); err != nil {
		t.Fatal(err)
	}
	modetest.Unreadable(t, shut)
	_, stderr, list, _ := leftOutExport(t, data)
	if !strings.Contains(stderr, "git status in "+data+"/dev: ") {
		t.Fatalf("stderr: %q", stderr)
	}
	if !strings.Contains(list, "git status in dev: ") || !strings.Contains(list, "shut") || strings.Contains(list, data) {
		t.Errorf("the list: %q", list)
	}
}

// A user's file the export can't read is said in the log, on stderr too:
// the list has it.
func TestExportsListNamesAUsersFileItCantRead(t *testing.T) {
	wk := wikitest.New(t, nil)
	if err := os.MkdirAll(wk.Store.StatePath(filepath.Join("watch", "alice.json")), 0o777); err != nil { // a folder: unreadable for root too
		t.Fatal(err)
	}
	r := &exportRun{clone: t.TempDir(), config: "user alice = x\n"}
	var err error
	if _, r.usersOut, _, err = exportUserFiles(wk, r.clone, []string{"alice"}); err != nil {
		t.Fatal(err)
	}
	if err := r.addLeftOut(wk); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(r.clone, wikiarchive.LeftOutName))
	if err != nil || !strings.Contains(string(b), "Zonewiki: export: .zone/watch/alice.json can't be read") || strings.Contains(string(b), wk.Store.Cfg.Data) {
		t.Errorf("the list: %q, %v", b, err)
	}
}

// An import passes the list by and says so, and the wiki it makes is the
// one made from an archive without it.
func TestImportPassesTheListOfWhatWasLeftOutBy(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	imported := func() (string, map[string]string) {
		t.Helper()
		file, _, _, _ := leftOutExport(t, data)
		to := filepath.Join(t.TempDir(), "to")
		var out, errs bytes.Buffer
		if code := importMain(wiki.NewWiki(), []string{file}, transferSpacesEnv(to), strings.NewReader(""), &out, &errs); code != 0 {
			t.Fatalf("import: %d %s", code, errs.String())
		}
		held := map[string]string{}
		err := filepath.WalkDir(to, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.Contains(p, "/.git/") || p == filepath.Join(to, ".zone", "imported") { // says when
				return err
			}
			b, err := os.ReadFile(p)
			held[strings.TrimPrefix(p, to)] = string(b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(out.String(), to, "TO"), held
	}
	plain, want := imported()
	transferSpacesWrite(t, data, map[string]string{"dev/c.md": "# C\n"})
	said, got := imported()
	if strings.Contains(plain, wikiarchive.LeftOutName) || strings.Count(said, wikiarchive.LeftOutName) != 1 {
		t.Errorf("the import said, of an archive without the list:\n%s\nof one with it:\n%s", plain, said)
	}
	if len(want) == 0 || len(got) != len(want) {
		t.Errorf("the wiki made: %d files, want %d", len(got), len(want))
	}
	for name, text := range want {
		if got[name] != text {
			t.Errorf("%s: %q, want %q", name, got[name], text)
		}
	}
}

// A list that can't be written fails the export: no archive that is
// without something and doesn't say so.
func TestExportFailsWhereItsListCantBeWritten(t *testing.T) {
	wk := transferR6Wiki(t)
	transferSpacesWrite(t, wk.Store.Cfg.Data, map[string]string{"dev/c.md": "# C\n"})
	r := &exportRun{clone: t.TempDir()}
	if err := os.MkdirAll(filepath.Join(r.clone, wikiarchive.LeftOutName, "x"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := r.addLeftOut(wk); err == nil {
		t.Error("no error")
	}
}

// A git store kept elsewhere: git's errors name its files there, and the
// list says of such a file its own name alone.
func TestExportsListDoesntSayWhereAGitStoreIs(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	away := filepath.Join(t.TempDir(), "away.git")
	if err := os.Rename(filepath.Join(data, "dev", ".git"), away); err != nil {
		t.Fatal(err)
	}
	transferSpacesWrite(t, data, map[string]string{"dev/.git": "gitdir: " + away + "\n"})
	transferSpacesWrite(t, away, map[string]string{"info/exclude": "x\n"})
	modetest.Unreadable(t, filepath.Join(away, "info", "exclude"))
	_, stderr, list, _ := leftOutExport(t, data)
	if !strings.Contains(stderr, away) {
		t.Fatalf("stderr: %q", stderr)
	}
	if !strings.Contains(list, "\n  git status in dev: ") || !strings.Contains(list, "'exclude'") || strings.Contains(list, filepath.Dir(away)) {
		t.Errorf("the list: %q", list)
	}
}

// The wiki's folder may have any name a folder can: the export neither
// stops at it nor says it in the list.
func TestExportsListOfAWikiInAnOddlyNamedFolder(t *testing.T) {
	from := transferSpacesWiki(t, nil)
	for _, odd := range []string{"a\nb", "a\xffb"} {
		data := filepath.Join(t.TempDir(), odd)
		if err := os.CopyFS(data, os.DirFS(from)); err != nil {
			t.Skip("no folder of such a name here: ", err)
		}
		shut := filepath.Join(data, "dev", "shut")
		if err := os.Mkdir(shut, 0o777); err != nil {
			t.Fatal(err)
		}
		modetest.Unreadable(t, shut)
		_, _, list, _ := leftOutExport(t, data)
		if !strings.Contains(list, "\n  git status in dev: ") || strings.Contains(list, filepath.Dir(data)) {
			t.Errorf("in %q the list: %q", odd, list)
		}
	}
}

// Unicode's own line breaks begin no line either.
func TestExportsNamesStayOnOneLine(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	transferSpacesWrite(t, data, map[string]string{"dev/c\u2028zonewiki export: well.md": "# C\n", "dev/d\u2029e.md": "# D\n"})
	_, stderr, list, _ := leftOutExport(t, data)
	for _, said := range []string{stderr, list} {
		if strings.ContainsAny(said, "\u2028\u2029") || !strings.Contains(said, `dev/c\u2028zonewiki export: well.md`) || !strings.Contains(said, `dev/d\u2029e.md`) {
			t.Errorf("said: %q", said)
		}
	}
}

// Where only an import leaves something out, the archive holds it: the
// list says so, and calls the archive that, not "this file", which in the
// list would be the list.
func TestExportsListOfWhatAnImportLeavesOut(t *testing.T) {
	r := &exportRun{clone: t.TempDir(), behind: []string{"the file of the space dev"}, tooBig: []string{"1", "2", "3", ".zone/spaces/main", "5"}}
	if err := r.addLeftOut(transferR6Wiki(t)); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(r.clone, wikiarchive.LeftOutName))
	if err != nil {
		t.Fatal(err)
	}
	list := string(b)
	if !strings.HasPrefix(list, "What this export of the wiki left out, or an import of this archive will leave out") ||
		!strings.Contains(list, "an import of this archive leaves out the file of the space dev.") ||
		!strings.Contains(list, "where this archive is imported, the main space is no one's") || strings.Contains(list, "this file") {
		t.Errorf("the list: %q", list)
	}
	// As of every kind, stderr names three.
	if !slices.ContainsFunc(r.leftOut, func(k leftOutKind) bool {
		return strings.HasPrefix(k.short, "1, 2, 3 and 2 more are too big to take along")
	}) {
		t.Errorf("stderr: %+v", r.leftOut)
	}
}

// leftOutAtStatus: an export of the wiki in data, with the shell lines do
// run once before it first asks git status, after the copy is made: what a
// running Zonewiki may do there.
func leftOutAtStatus(t *testing.T, data, do string) (stderr, list string) {
	t.Helper()
	cutGit(t, `case " $* " in *" status "*) if [ ! -e "$dir/asked" ]; then
 touch "$dir/asked"
 cd '`+data+`' && {
`+do+`
 } >&2 || exit 1
 cd "$OLDPWD"
fi;; esac`)
	_, stderr, list, _ = leftOutExport(t, data)
	return stderr, list
}

// A text not committed when the copy is made, and committed before git is
// asked what isn't: neither in the copy nor pending, it is named all the
// same, also where its page has moved to another space since.
func TestExportsListNamesWhatWasCommittedMeanwhile(t *testing.T) {
	for name, more := range map[string]string{"committed": "", "and moved": `
  git -C dev rm -q --cached late.md && mv dev/late.md main/late.md && git -C dev commit -q -m move
  git -C main add late.md && git -C main commit -q -m move`} {
		t.Run(name, func(t *testing.T) {
			data := transferSpacesWiki(t, nil)
			transferSpacesWrite(t, data, map[string]string{"dev/late.md": "# Late\n", "dev/b.md": "# Typed\n"})
			stderr, list := leftOutAtStatus(t, data, "git -C dev add -A && git -C dev commit -q -m late"+more)
			if !strings.Contains(stderr, "changed while the export was made") {
				t.Errorf("stderr: %q", stderr)
			}
			for _, line := range []string{"\n  dev/late.md\n", "\n  dev/b.md\n"} {
				if strings.Count(list, line) != 1 {
					t.Errorf("the list hasn't the line %q once:\n%s", line, list)
				}
			}
			if strings.Contains(list, "aren't committed yet") {
				t.Errorf("the list calls it not committed:\n%s", list)
			}
		})
	}
}

// Where git can't tell what was committed meanwhile, the export says so,
// never that nothing was.
func TestExportSaysWhenItCantTellWhatWasCommittedMeanwhile(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	stderr, list := leftOutAtStatus(t, data, "rm dev/.git/HEAD")
	for _, said := range []string{stderr, list} {
		if !strings.Contains(said, "which files changed while the export was made can't all be told") || !strings.Contains(said, "dev: ") {
			t.Errorf("said: %q", said)
		}
	}
	if strings.Contains(list, data) {
		t.Errorf("the list says where the wiki is: %q", list)
	}
}

// The texts users left in a conflict stay behind, and the export says so:
// whose and of which page, none of their words.
func TestExportsListNamesTheDraftsLeft(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	at := time.Now().Format(time.RFC3339)
	draft := `{"content":"my words","base":"","at":"` + at + `"}`
	transferSpacesWrite(t, data, map[string]string{
		".zone/drafts/alice/dev/b.json": draft, ".zone/drafts/_/main/home.json": draft, ".zone/drafts/bob/dev/b.json": "my words, cut o"})
	if err := os.Symlink(t.TempDir(), filepath.Join(data, ".zone", "drafts", "carol")); err != nil {
		t.Skip("no links here: ", err)
	}
	_, stderr, list, _ := leftOutExport(t, data)
	for _, said := range []string{stderr, list} {
		if !strings.Contains(said, "3 texts left unsaved in the editor aren't in the export") || !strings.Contains(said, ".zone/drafts/carol: it is a link") ||
			strings.Contains(said, "my words") || strings.Contains(said, data) {
			t.Errorf("said: %q", said)
		}
	}
	for _, line := range []string{".zone/drafts/_/main/home.json (of the page main/home)", ".zone/drafts/alice/dev/b.json (alice's, of the page dev/b)",
		".zone/drafts/bob/dev/b.json (bob's, of the page dev/b; it can't be read: it is damaged)"} {
		if strings.Count(list, "\n  "+line+"\n") != 1 {
			t.Errorf("the list hasn't the line %q once:\n%s", line, list)
		}
	}
}

// A draft its user saves while the export looks around is told as one or
// as a change of the page, never as neither: the drafts are looked at
// before git is asked.
func TestExportsListMissesNoDraftSavedMeanwhile(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	transferSpacesWrite(t, data, map[string]string{
		".zone/drafts/alice/dev/b.json": `{"content":"# Mine","base":"","at":"` + time.Now().Format(time.RFC3339) + `"}`})
	if _, list := leftOutAtStatus(t, data, "rm .zone/drafts/alice/dev/b.json"); !strings.Contains(list, "alice's, of the page dev/b") {
		t.Errorf("the list: %q", list)
	}
}

// A sparse index, about which git has a hint to say each time it reads it
// whole, is no reason to doubt what git answered: nothing is left out, and a
// new file outside the sparse folders is named (3).
func TestExportOfASpaceWithASparseIndex(t *testing.T) {
	data := transferSpacesWiki(t, map[string]map[string]string{"dev": {"in/a.md": "# A\n", "out/b.md": "# B\n"}})
	dev := filepath.Join(data, "dev")
	transferSpacesGit(t, dev, "sparse-checkout", "init", "--cone", "--sparse-index")
	transferSpacesGit(t, dev, "sparse-checkout", "set", "in")
	if _, stderr, list, told := leftOutExport(t, data); told {
		t.Errorf("stderr %q, the list %q", stderr, list)
	}
	transferSpacesWrite(t, data, map[string]string{"dev/out/new.md": "# New\n"})
	if _, stderr, list, _ := leftOutExport(t, data); !strings.HasSuffix(stderr, "(exit code 3).\n") || !strings.Contains(list, "\n  dev/out/new.md\n") {
		t.Errorf("a new file: stderr %q, the list %q", stderr, list)
	}
}

// Edits git was told not to look at (assume-unchanged, skip-worktree), which
// git status passes by, are named apart, a marked file deleted too; a
// marked file that is as the history has it isn't, nor one a sparse checkout
// left out of the folder. The repository's own index keeps the marks.
func TestExportNamesEditsGitWasToldNotToLookAt(t *testing.T) {
	const odd = "a\n\"q.md"
	data := transferSpacesWiki(t, map[string]map[string]string{"dev": {"assumed.md": "# A\n", "skipped.md": "# S\n", "both.md": "# T\n", odd: "# O\n",
		"gone.md": "# G\n", "same.md": "# M\n", "sparse.md": "# P\n", "unmarked.md": "# N\n"}})
	dev := filepath.Join(data, "dev")
	mark := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dev, "update-index"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git update-index %q: %v %s", args, err, out)
		}
	}
	mark("--assume-unchanged", "assumed.md", "both.md", odd, "gone.md", "same.md")
	mark("--skip-worktree", "skipped.md", "both.md", "sparse.md")
	index := filepath.Join(dev, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if _, stderr, list, told := leftOutExport(t, data); strings.Contains(stderr+list, "same.md") || told {
		t.Errorf("nothing edited: the list %q, stderr %q", list, stderr)
	}
	transferSpacesWrite(t, data, map[string]string{"dev/assumed.md": "# Mine\n", "dev/skipped.md": "# Mine\n", "dev/both.md": "# Mine\n", "dev/" + odd: "# Mine\n", "dev/plain.md": "# New\n"})
	for _, name := range []string{"gone.md", "sparse.md"} {
		if err := os.Remove(filepath.Join(dev, name)); err != nil {
			t.Fatal(err)
		}
	}
	_, stderr, list, _ := leftOutExport(t, data)
	if !strings.Contains(stderr, "5 files hold changes that git was told not to look at") || !strings.HasSuffix(stderr, "(exit code 3).\n") {
		t.Errorf("stderr: %q", stderr)
	}
	for _, name := range []string{"assumed.md", "skipped.md", "both.md", `a\n"q.md`, "gone.md", "plain.md"} {
		if strings.Count(list, "\n  dev/"+name+"\n") != 1 {
			t.Errorf("the list hasn't %s once:\n%s", name, list)
		}
	}
	if strings.Contains(list, "same.md") || strings.Contains(list, "sparse.md") {
		t.Errorf("the list names a file that holds no change:\n%s", list)
	}
	if after, err := os.ReadFile(index); err != nil || !bytes.Equal(before, after) {
		t.Errorf("the repository's index was written: %v", err)
	}

	// A file that can't be read, marked or not, isn't said changed, nor passed
	// by: it can't be told, 4.
	if modetest.FolderModeHolds(t) {
		for _, name := range []string{"same.md", "unmarked.md"} {
			if err := os.Chmod(filepath.Join(dev, name), 0); err != nil {
				t.Fatal(err)
			}
			_, unread, list, _ := leftOutExport(t, data)
			if !strings.HasSuffix(unread, "(exit code 4).\n") || !strings.Contains(unread, "5 files hold changes that git was told not to look at") ||
				strings.Count(list, "dev/"+name) != 1 ||
				!strings.Contains(list, "\n  dev/"+name+" can't be read (permission denied), so whether it holds changes isn't known\n") {
				t.Errorf("%s unread: stderr %q, the list:\n%s", name, unread, list)
			}
			if err := os.Chmod(filepath.Join(dev, name), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	// The same of a git store kept apart, which the space's .git names.
	apart := filepath.Join(t.TempDir(), "apart.git")
	if err := os.Rename(filepath.Join(dev, ".git"), apart); err != nil {
		t.Fatal(err)
	}
	transferSpacesWrite(t, data, map[string]string{"dev/.git": "gitdir: " + apart + "\n"})
	if _, again, _, _ := leftOutExport(t, data); again != stderr {
		t.Errorf("a git store kept apart: stderr %q, want %q", again, stderr)
	}

	// Where git can't take the marks off its copy, that is said, 4, beside
	// what git status names.
	cutGit(t, `case " $* " in *" update-index "*) echo "no marks today" >&2; exit 1;; esac`)
	_, stderr, list, _ = leftOutExport(t, data)
	if !strings.HasSuffix(stderr, "(exit code 4).\n") || !strings.Contains(list, "git update-index in dev: no marks today") || !strings.Contains(list, "\n  dev/plain.md\n") {
		t.Errorf("a git update-index that fails: stderr %q, the list %q", stderr, list)
	}
}
