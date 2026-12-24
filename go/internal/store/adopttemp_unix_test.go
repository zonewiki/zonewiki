package store

import (
	"slices"
	"strings"
	"testing"
)

// adoptedHeadSpace: the key dev with its first commit and one for each of
// pages, on the disk, and its commits, the first first.
func adoptedHeadSpace(t *testing.T, pages ...string) (*Store, []string) {
	t.Helper()
	st := firstWriteStore(t, true)
	for _, p := range pages {
		if _, err := firstWriteLand(t, st, "dev/"+p+".md", p+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	shas := strings.Fields(cloneGit(t, st.repoOf("dev").dir(), "rev-list", "--reverse", "HEAD"))
	if len(shas) != len(pages)+1 {
		t.Fatalf("%d commits, want %d", len(shas), len(pages)+1)
	}
	return st, shas
}

// TestAdoptedHeadOnlyTheAdoptsOwn: the source's commit is told only where
// the list's commit is the last at the key's place and lies on one: with one
// more on top, none below, no commit on the list, or no such commit there,
// it is an error, so a second run finishes nothing.
func TestAdoptedHeadOnlyTheAdoptsOwn(t *testing.T) {
	st, shas := adoptedHeadSpace(t, "a", "b")
	one, alone := adoptedHeadSpace(t, "a")
	cloneGit(t, one.repoOf("dev").dir(), "update-ref", "HEAD", alone[0])
	for name, c := range map[string]struct {
		st        *Store
		sha, want string
		says      string
	}{
		"its commit last":  {st, shas[2], shas[1], ""},
		"one more on top":  {st, shas[1], "", "it was written in since"},
		"none below":       {one, alone[0], "", "lies on no single commit"},
		"no commit listed": {st, "", "", "its folder"},
		"another's commit": {st, strings.Repeat("ab", 20), "", "its folder"},
	} {
		got, err := c.st.AdoptedHead(RepoMade{Key: "dev", How: RepoByAdopt, Sha: c.sha})
		if got != c.want || (err != nil) != (c.says != "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %q, %v; want %q, %q", name, got, err, c.want, c.says)
		}
	}
	if _, err := st.AdoptedHead(RepoMade{Key: "loft", How: RepoByAdopt, Sha: shas[2]}); err == nil {
		t.Error("nothing at the place: no error")
	}
}

// TestFinishTempsSaysAnAdoptWasCutOff: a start that finishes the temp
// folder of an adopt cut off after its line logs that the same command goes
// on; one of a first write says nothing of an adopt, nor one of an adopt
// that wasn't listed.
func TestFinishTempsSaysAnAdoptWasCutOff(t *testing.T) {
	for _, listed := range []bool{true, false} {
		st := finishTempsStore(t, true)
		finishAdoptsStage(t, st, "dev", listed)
		next, log := finishTempsNext(t, st)
		_, there := reposListOf(t, next)["dev"]
		if said := strings.Contains(log, "an adopt of dev was cut off: run the same command again"); said != listed || there != listed {
			t.Errorf("listed %v: said %v, on the list %v: %s", listed, said, there, log)
		}
	}
	st := finishTempsStore(t, true)
	finishTempsCut(t, st, "plans", stepListStore)
	if next, log := finishTempsNext(t, st); strings.Contains(log, "an adopt of") || !slices.Contains(takeFolderKeys(next), "plans") {
		t.Errorf("a first write's: %s", log)
	}
}
