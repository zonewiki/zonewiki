package accesstest_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// accesstestTB: a TB whose Fatal is caught (failed) and ends only the
// goroutine it runs in.
type accesstestTB struct {
	testing.TB
	failed string
}

func (f *accesstestTB) Helper()           {}
func (f *accesstestTB) Fatal(args ...any) { f.failed = fmt.Sprint(args...); runtime.Goexit() }

// A helper that can't do what it says fails the test, so that no test goes
// on without its setup: main/a.md is a file, so nothing is written below
// it. A row for each check no later step of its helper makes up for. That
// each does its work is what the tests of the layers show, which stand on it.
func TestAHelperThatCannotFailsTheTest(t *testing.T) {
	storetest.OnDiskOnly(t, "a file where a folder should be")
	const under = "main/a.md/b.md"
	for _, c := range []struct {
		name string
		do   func(t testing.TB, ac *access.Access)
		said string
	}{
		{"Land", func(t testing.TB, ac *access.Access) {
			accesstest.Land(t, ac, "alice", "Save", map[string]string{under: "# B\n"})
		}, "leads through a file"},
		{"LandEdit", func(t testing.TB, ac *access.Access) { accesstest.LandEdit(t, ac, "alice", under, "# B\n", false) }, "leads through a file"},
		{"LandDraft", func(t testing.TB, ac *access.Access) { accesstest.LandDraft(t, ac, under, "alice", "# B\n") }, "leads through a file"},
		{"MakeOld", func(t testing.TB, ac *access.Access) { accesstest.MakeOld(t, ac, "main/none.md") }, "no such file"},
		{"ByHand removing", func(t testing.TB, ac *access.Access) { accesstest.ByHand(t, ac, "main/none.md", nil) }, "no such file"},
		{"TakeConfig", func(t testing.TB, ac *access.Access) { accesstest.TakeConfig(t, ac, "[users\n") }, "config line 1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ac := wikitest.New(t, map[string]string{"main/a": "# A\n"}).Access
			ac.PageStore() // opened, as a layer's wiki has it before LandEdit
			f, done := &accesstestTB{TB: t}, make(chan struct{})
			go func() { defer close(done); c.do(f, ac) }()
			<-done
			if !strings.Contains(f.failed, c.said) {
				t.Errorf("it failed the test with %q, want the reason: %s", f.failed, c.said)
			}
		})
	}
}
