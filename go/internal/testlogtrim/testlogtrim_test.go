package testlogtrim

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// No TestMain here: through a Run that lost the exit code, this package's
// own failures would pass too.

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// probe: a package whose one test reads a file of the module, a variable
// and files of its own, and which says what log Run left for Go.
const probe = `package probe

import (
	"flag"
	"fmt"
	"os"
	"testing"

	"zonewiki/internal/testlogtrim"
)

func TestMain(m *testing.M) {
	code := testlogtrim.Run(m)
	log, err := os.ReadFile(flag.Lookup("test.testlogfile").Value.String())
	fmt.Printf("%s%v\n", log, err)
	os.Exit(code)
}

func TestProbe(t *testing.T) {
	if os.Getenv("PROBE_ASKED") == "fail" {
		t.Fatal("asked to fail")
	}
	if _, err := os.ReadFile("../read.txt"); err != nil {
		t.Fatal(err)
	}
	own := t.TempDir() + "/own.txt"
	if err := os.WriteFile(own, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(own); err != nil {
		t.Fatal(err)
	}
}
`

// The real go test, on a small module with this package in it: it takes the
// trimmed log, and the test reruns when what it asked for changes. Fails
// when Go names its flag or writes its log in another way.
func TestGoRerunsByTheTrimmedLog(t *testing.T) {
	mod, tmp := t.TempDir(), t.TempDir()
	src, err := os.ReadFile("testlogtrim.go")
	if err != nil {
		t.Fatal(err)
	}
	put(t, mod+"/go.mod", "module zonewiki\n\ngo 1.27\n")
	put(t, mod+"/internal/testlogtrim/testlogtrim.go", string(src))
	put(t, mod+"/probe/probe_test.go", probe)
	put(t, mod+"/tmp/empty", "")
	// Go caches no result of a file changed in the last two seconds.
	read := func(text string, age time.Duration) {
		put(t, mod+"/read.txt", text)
		if err := os.Chtimes(mod+"/read.txt", time.Time{}, time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	read("one", 2*time.Hour)

	for _, step := range []struct {
		what, env, tmp string
		before         func()
		cached, own    bool // own: the test's own files are in the log
		fails          bool
	}{
		{what: "first", env: "a", tmp: tmp},
		{what: "nothing changed", env: "a", tmp: tmp, cached: true},
		{what: "the file it read changed", env: "a", tmp: tmp, before: func() { read("two", time.Hour) }},
		{what: "nothing changed since", env: "a", tmp: tmp, cached: true},
		{what: "the variable changed", env: "b", tmp: tmp},
		{what: "the temporary folder in the module", env: "c", tmp: mod + "/tmp", own: true},
		{what: "a test fails", env: "fail", tmp: tmp, fails: true},
	} {
		if step.before != nil {
			step.before()
		}
		cmd := exec.Command("go", "test", "-v", "./probe")
		cmd.Dir = mod
		cmd.Env = append(os.Environ(), "PROBE_ASKED="+step.env, "TMPDIR="+step.tmp)
		b, err := cmd.CombinedOutput()
		out := string(b)
		if (err != nil) != step.fails {
			t.Fatalf("%s: %v, want an error: %v\n%s", step.what, err, step.fails, out)
		}
		if step.fails {
			if !strings.Contains(out, "asked to fail") {
				t.Errorf("%s: not by the probe\n%s", step.what, out)
			}
			continue
		}
		if got := strings.Contains(out, "(cached)"); got != step.cached {
			t.Errorf("%s: cached %v, want %v\n%s", step.what, got, step.cached, out)
		}
		if !strings.Contains(out, "\ngetenv PROBE_ASKED\n") || !strings.Contains(out, "\nopen ../read.txt\n") {
			t.Errorf("%s: the log lacks what the test asked for\n%s", step.what, out)
		}
		if got := strings.Contains(out, "own.txt\n"); got != step.own {
			t.Errorf("%s: the test's own files in the log: %v, want %v\n%s", step.what, got, step.own, out)
		}
	}
}

func TestTrimKeepsWhatGoMayResolve(t *testing.T) {
	mod, tmp := t.TempDir(), t.TempDir()
	put(t, mod+"/go.mod", "module x\n")
	put(t, mod+"/pkg/tmp/empty", "")
	put(t, tmp+"/there/a", "")
	link := t.TempDir() + "/link"
	if err := os.Symlink(mod+"/pkg/tmp", link); err != nil {
		t.Fatal(err)
	}
	kept := "# test log\ngetenv HOME\nopen ../a.txt\nchdir " + tmp + "/gone\nstat " + mod + "/pkg/b\n" +
		"open " + tmp + "/there/a\nstat " + tmp + "/../up\nstat " + tmp + "\n"
	own := func(tmp string) string { return "open " + tmp + "/gone/a\nstat " + tmp + "/gone\n" }

	for _, c := range []struct {
		what, tmp, log, want string
		dir                  string // the package's; "": the module's pkg
		blocked              bool   // the trimmed log can't be written
		fails                bool
	}{
		{what: "trimmed", tmp: tmp, log: kept + own(tmp), want: kept},
		{what: "a slash after the folder's name", tmp: tmp + "/", log: kept + own(tmp), want: kept},
		{what: "in the module", tmp: mod + "/pkg/tmp", log: own(mod + "/pkg/tmp")},
		{what: "in the module by a link", tmp: link, log: own(link)},
		{what: "a relative folder", tmp: "..", log: "stat ../gone\n"},
		{what: "no module", tmp: tmp, log: own(tmp), dir: t.TempDir(), fails: true},
		{what: "a last line cut off", tmp: tmp, log: own(tmp) + "open /x", fails: true},
		{what: "not writable", tmp: tmp, log: own(tmp), blocked: true, fails: true},
	} {
		if c.want == "" {
			c.want = c.log
		}
		if c.dir == "" {
			c.dir = mod + "/pkg"
		}
		log := t.TempDir() + "/testlog.txt"
		put(t, log, c.log)
		if c.blocked {
			put(t, log+".trimmed/x", "")
		}
		if err := trim(log, c.tmp, c.dir); (err != nil) != c.fails {
			t.Errorf("%s: %v, want an error: %v", c.what, err, c.fails)
		}
		if got, err := os.ReadFile(log); err != nil || string(got) != c.want {
			t.Errorf("%s: %v, the log is\n%swant\n%s", c.what, err, got, c.want)
		}
	}
}
