package accesstest_test

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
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
// it, and in some rows so is the folder of the spaces' files. That each
// does its work is what the tests of the layers show, which stand on it.
func TestAHelperThatCannotFailsTheTest(t *testing.T) {
	storetest.OnDiskOnly(t, "a file where a folder should be")
	const under = "main/a.md/b.md"
	text := "# B\n"
	noSpaceFiles := func(t *testing.T, ac *access.Access) {
		dir := ac.StatePath(people.SpaceFilesDir)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name  string
		first func(t *testing.T, ac *access.Access)
		do    func(t testing.TB, ac *access.Access)
		said  string
	}{
		{"Land", nil, func(t testing.TB, ac *access.Access) {
			accesstest.Land(t, ac, "alice", "Save", map[string]string{under: text})
		}, "leads through a file"},
		{"LandEdit", nil, func(t testing.TB, ac *access.Access) { accesstest.LandEdit(t, ac, "alice", under, text, false) }, "leads through a file"},
		{"ByHand", nil, func(t testing.TB, ac *access.Access) { accesstest.ByHand(t, ac, under, &text) }, "not a directory"},
		{"ByHand removing", nil, func(t testing.TB, ac *access.Access) { accesstest.ByHand(t, ac, "main/none.md", nil) }, "no such file"},
		{"PutFile", nil, func(t testing.TB, ac *access.Access) { accesstest.PutFile(t, ac, under, []byte(text)) }, "not a directory"},
		{"WritePage", nil, func(t testing.TB, ac *access.Access) { accesstest.WritePage(t, ac, under) }, "not a directory"},
		{"TakeConfig", nil, func(t testing.TB, ac *access.Access) { accesstest.TakeConfig(t, ac, "[users\n") }, "config line 1"},
		{"TakeConfig of a group", noSpaceFiles, func(t testing.TB, ac *access.Access) {
			accesstest.TakeConfig(t, ac, "[user alice]\npassword = "+people.HashPassword("pw")+"\ngroups = dev\n")
		}, ".zone/spaces"},
		{"Groups", noSpaceFiles, func(t testing.TB, ac *access.Access) { accesstest.Groups(t, ac, nil, "alice:dev") }, ".zone/spaces"},
		{"WriteSpace", noSpaceFiles, func(t testing.TB, ac *access.Access) {
			accesstest.WriteSpace(t, ac, "garden", "members = alice:owns\n")
		}, ".zone/spaces"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ac := wikitest.New(t, map[string]string{"main/a": "# A\n"}).Access
			ac.PageStore() // opened, as a layer's wiki has it before LandEdit
			if c.first != nil {
				c.first(t, ac)
			}
			f, done := &accesstestTB{TB: t}, make(chan struct{})
			go func() { defer close(done); c.do(f, ac) }()
			<-done
			if !strings.Contains(f.failed, c.said) {
				t.Errorf("it failed the test with %q, want the reason: %s", f.failed, c.said)
			}
		})
	}
}
