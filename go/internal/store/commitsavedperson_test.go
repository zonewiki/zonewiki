package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/gitrepo"
)

// commitSavedByHand: in dev, on a save of its pages p, old and same, a
// person's commit that changes p, takes old away and adds new, lost in the
// cut as cut leaves the branch: the save's commit and theirs.
func commitSavedByHand(t *testing.T, cut func(m *mendStart, ref string)) (m *mendStart, save, own string) {
	t.Helper()
	m = newMendStart(t)
	m.commitSavedLand(routedText("dev/p.md", "# saved\n"), routedText("dev/old.md", "# old\n"), routedText("dev/same.md", "# same\n"))
	save = m.head("dev")
	dir := filepath.Join(m.Cfg.Data, "dev")
	m.write(filepath.Join(dir, "p.md"), "# typed\n")
	m.write(filepath.Join(dir, "new.md"), "# new\n")
	if err := os.Remove(filepath.Join(dir, "old.md")); err != nil {
		t.Fatal(err)
	}
	storeGit(t, m.Store, "dev", "add", "-A")
	storeGit(t, m.Store, "dev", "-c", "user.name=bob", "-c", "user.email=bob@example.org", "commit", "-q", "-m", "By hand")
	own = m.head("dev")
	m.commitSavedLose("dev", save)
	ref := strings.TrimSpace(storeGit(t, m.Store, "dev", "symbolic-ref", "HEAD"))
	cut(m, ref)
	return m, save, own
}

// A space whose last commit, a person's, a cut took waits for the admin,
// whether git's log shows it or not. Put back by hand, as Zonewiki's log says,
// what that commit had changed lies there as it was, a page deleted too,
// uncommitted, through a second start. The next save of the page makes two
// versions: the person's text, then its own.
func TestCommitSavedLeavesWhatAPersonsLostCommitHad(t *testing.T) {
	for name, cut := range map[string]func(m *mendStart, ref string){
		"its line in the log": func(*mendStart, string) {},
		"no line": func(m *mendStart, ref string) {
			log, err := os.ReadFile(m.path("dev", "logs/"+ref))
			if err != nil {
				m.t.Fatal(err)
			}
			lines := strings.SplitAfter(string(log), "\n")
			m.write(m.path("dev", "logs/"+ref), strings.Join(lines[:len(lines)-2], ""))
		},
		"the branch's file torn": func(m *mendStart, ref string) { m.write(m.path("dev", ref), "") },
	} {
		t.Run(name, func(t *testing.T) {
			m, save, own := commitSavedByHand(t, cut)
			log := m.commitSavedStart()
			finishSays(t, "the start", log, "and was left as it is", "update-ref '")
			ref, id := gitrepo.HeadID(m.path("dev", ""))
			if id != own && id != "" || m.whole() != "[plans]" {
				t.Errorf("the start: dev at %s, want it left at %s; the mark names %s", id, own, m.whole())
			}
			if id == "" { // the torn file out of .git first
				if err := os.Rename(m.path("dev", ref), filepath.Join(t.TempDir(), "torn")); err != nil {
					t.Fatal(err)
				}
			}
			storeGit(t, m.Store, "dev", "update-ref", ref, save)
			m.commitSavedStart()
			lies := func(when string) {
				t.Helper()
				entries, status := m.commitSavedEntries("dev", save)
				if m.head("dev") != save || entries != "" || status != "A new.md D old.md M p.md" || m.whole() != "[dev plans]" {
					t.Errorf("%s: dev at %s, want %s; entries %q, left %q, the mark names %s", when, m.head("dev"), save, entries, status, m.whole())
				}
				for file, want := range map[string]string{"p.md": "# typed\n", "new.md": "# new\n", "same.md": "# same\n"} {
					if b, err := os.ReadFile(filepath.Join(m.Cfg.Data, "dev", file)); err != nil || string(b) != want {
						t.Errorf("%s: %s holds %q, %v", when, file, b, err)
					}
				}
			}
			lies("put back")
			if err := os.Remove(m.StatePath(bootedName)); err != nil {
				t.Fatal(err)
			}
			if log := m.commitSavedStart(); strings.Contains(log, "a power cut broke the") {
				t.Errorf("the next start: %s", log)
			}
			lies("the next start")

			// As a save of the page does with a text not committed yet.
			if _, err := m.Land(Landing{Message: "Edited by hand", Also: []string{filepath.Join(m.Cfg.Data, "dev", "p.md")}, Keep: true}); err != nil {
				t.Fatal(err)
			}
			m.commitSavedLand(routedText("dev/p.md", "# after\n"))
			if entries, status := m.commitSavedEntries("dev", save); strings.Count(entries, " M p.md") != 2 || !strings.HasSuffix(entries, ": Save] M p.md") || status != "A new.md D old.md" {
				t.Errorf("a save after it: entries %q, left %q", entries, status)
			}
			if was := storeGit(t, m.Store, "dev", "show", "HEAD~1:p.md"); was != "# typed" {
				t.Errorf("the version before the save's holds %q", was)
			}
		})
	}
}
