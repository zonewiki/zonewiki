//go:build faultpoints

package wiki

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
)

// A start that names the wiki, killed at each of its writes in turn, the
// durable ones (the format file, .zone/repos, the main space's file) and
// the others (the fault matrix's build: ZONE_FAULT=<step>:<n>:kill, in a process of its
// own, the test run again, as Zonewiki's start reads it), is finished by
// the next start: the wiki named, in format 4. Until a start runs through
// without reaching the nth write.
func TestNamingKilledAtEachWriteIsFinishedByTheNextStart(t *testing.T) {
	if dir := os.Getenv("NAMING_FAULT_DIR"); dir != "" {
		namingFaultStart(t, os.Getenv("ZONE_FAULT") == "")
		return
	}
	durable := namingFaultKills(t, "durable")
	for _, file := range []string{store.FormatFileName, ".zone/" + store.ReposListName, people.SpaceFileName(place.MainSpaceFile)} {
		if !strings.Contains(durable, "/"+file+"\"") {
			t.Errorf("no kill at the write of %s: a naming's kill there isn't tested\n%s", file, durable)
		}
	}
	namingFaultKills(t, "write")
}

// namingFaultTest: the test whose children are starts.
const namingFaultTest = "TestNamingKilledAtEachWriteIsFinishedByTheNextStart"

// namingAnswer: the wiki's first user name added at /setup, with the answer.
func namingAnswer(wk *Wiki, name string, answer spaces.WhoFor) error {
	return wk.Spaces.NameWikiFor(name, answer, func(f *settingsfile.File) error {
		f.Set(name, "password", people.HashPassword(name+"-pw"))
		f.Set(name, "role", "admin")
		return nil
	})
}

// "Just me" at /setup killed at each write of it: alice is never there
// without the list, so no start opens the main space; and while she isn't,
// the question is open again, and the other answer replaces what was left.
// Until it runs through without reaching the nth write.
func TestJustMeKilledAtEachWriteNeverOpensTheMainSpace(t *testing.T) {
	if dir := os.Getenv("NAMING_FAULT_DIR"); dir != "" {
		wk := NewWiki()
		s := wk.OpenFolder(false)
		wk.MakeReady(wk.StartFromSettings(s))
		if err := namingAnswer(wk, "alice", spaces.JustMe); err != nil {
			t.Fatal(err)
		}
		return
	}
	before, added := 0, 0 // kills before alice is there, and runs that added her
	for _, step := range []string{"durable", "write"} {
		for n := 1; ; n++ {
			wk := namingWiki(t, false)
			namingStart(wk)
			wk.Settle()
			out, err := namingFaultRun("TestJustMeKilledAtEachWriteNeverOpensTheMainSpace", wk.Store.Cfg.Data, step+":"+strconv.Itoa(n)+":kill")
			reached := strings.Contains(out, "fault point "+step)
			if !reached && err != nil || n > 20 {
				t.Fatalf("%s %d: %v\n%s", step, n, err, out)
			}
			wk = namingNext(t, wk)
			kind := namingStart(wk)
			if len(wk.Store.Settings().Users) > 0 {
				added++
				if !wk.Store.Settings().NobodyInMain() {
					t.Errorf("killed at %s %d, alice added (%v): somebody is in the main space", step, n, kind)
				}
			} else if !reached {
				t.Errorf("%s %d: no kill, and alice isn't added\n%s", step, n, out)
			} else if err := wk.Spaces.WhoForAsked(); err != nil {
				t.Errorf("killed at %s %d: not asked again: %v", step, n, err)
			} else if err := namingAnswer(wk, "bob", spaces.MeAndOthers); err != nil || !wk.Access.CanSee(access.AsUser("bob"), "main/index") {
				t.Errorf("killed at %s %d: the other answer: %v", step, n, err)
			} else {
				before++
			}
			if !reached {
				break
			}
		}
	}
	if before < 1 || added < 3 { // two of them ran through
		t.Errorf("%d kills before alice was added and %d runs after: a kill on each side isn't tested", before, added)
	}
}

// namingFaultKills: a start naming a new wiki killed at its nth write that
// asks the fault point step, for each n, and the next start seen to
// finish it; the fault points reached, a line each.
func namingFaultKills(t *testing.T, step string) (reached string) {
	t.Helper()
	for n := 1; ; n++ {
		if n > 60 {
			t.Fatal("a start with more than 60 writes: the loop doesn't end")
		}
		wk := namingWiki(t, true)
		wk.Settle()
		out, err := namingFaultRun(namingFaultTest, wk.Store.Cfg.Data, step+":"+strconv.Itoa(n)+":kill")
		if !strings.Contains(out, "fault point "+step) {
			if err != nil {
				t.Fatalf("%s %d not reached, and the start failed: %v\n%s", step, n, err, out)
			}
			return reached // every write of the start was a kill point
		}
		for line := range strings.Lines(out) {
			if strings.HasPrefix(line, "fault point") {
				t.Log(strings.TrimSpace(line))
				reached += line
			}
		}
		if out, err := namingFaultRun(namingFaultTest, wk.Store.Cfg.Data, ""); err != nil {
			t.Errorf("killed at %s %d, the next start: %v\n%s", step, n, err, out)
		}
	}
}

// namingFaultRun: the test named so run again as a start of the wiki in dir, with
// ZONE_FAULT=fault ("": none); its output and error.
func namingFaultRun(test, dir, fault string) (string, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^"+test+"$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "NAMING_FAULT_DIR="+dir, "ZONE_DATA="+dir, "ZONE_FAULT="+fault)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// namingFaultStart: Zonewiki's start of the wiki in ZONE_DATA, as main
// makes it; where it is to finish (no fault point), the wiki named after.
func namingFaultStart(t *testing.T, finishes bool) {
	wk := NewWiki()
	s := wk.OpenFolder(false)
	kind := wk.StartFromSettings(s)
	wk.MakeReady(kind)
	wk.Settle()
	if !finishes {
		return
	}
	if kind == store.NotNamed {
		t.Error("the start found the wiki not named")
	}
	namingNamed(t, wk)
}
