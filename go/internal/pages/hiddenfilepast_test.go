package pages

import (
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
)

// The history shows no file of a folder not for sharing in sharing mode,
// whatever it is: an upload, one in a folder below the uploads, a task's
// file, one put there by hand, also in the tasks' folder. The tasks and
// lists themselves stay, as noshare hides no task. A .md file that is no
// page is hidden by the tag in its own text too, one that is gone is not.
func TestTheHistoryInSharingModeHidesFilesNotForSharing(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/p": "# P\n", "main/plan.csv": "---\ntags: noshare\n---\n# Plan\n"})
	s := noshareSwapTo(cn, []string{"~/alice/"}, "noshare")
	s.Users = map[string]*people.User{"alice": {Name: "alice", Role: people.RoleEditor}}
	cn.Current.Store(s)
	const own, id = "~/alice/home/", "d0000000-0000-4000-8000-00000000000d"
	tagged := "---\ntags: noshare\n---\n# T\n"
	for rel, text := range map[string]string{
		"main/_assets/tagged.md":                         tagged,
		"main/_assets/tagged-crlf.md":                    "---\r\ntags: [a, NoShare]\r\n---\r\n# T\r\n",
		"main/_assets/plain.md":                          "# Plain\n\n#noshare in a sentence\n",
		"main/quince:tagged.md":                          tagged,
		"main/_assets/beside.pdf.md":                     tagged,
		"main/_assets/Capitals.MD":                       tagged,
		"main/_assets/Plain.MD":                          "# Plain\n",
		"main/Capitals.MD":                               tagged,
		"main/_tasks/files/" + id + "/_assets/plain.md":  "# Plain\n",
		"main/_tasks/files/" + id + "/_assets/tagged.md": tagged,
	} {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		accesstest.Mirror(t, cn.Access, rel)
	}
	past := cn.PastSeer(access.AsUser("alice"))
	for path, shared := range map[string]bool{
		own + "_assets/quince.pdf":                         false,
		own + "_assets/sub/quince.pdf":                     false,
		own + "_tasks/files/" + id + "/_assets/quince.pdf": false,
		own + "_tasks/files/" + id + "/quince.pdf":         false,
		own + "_tasks/quince.pdf":                          false,
		own + "quince.csv":                                 false,
		own + "p.md":                                       false,
		own + "_tasks/tasks.json":                          true,
		own + "_tasks/closed-2026-01.json":                 true,
		own + "_tasks/lists.json":                          true,
		own + "_tasks/lists/garden/tasks.json":             true,
		"main/_assets/quince.pdf":                          true,
		"main/quince.csv":                                  true,
		"main/plan.csv":                                    true, // the tag is that of the page main/plan.csv, in plan.csv.md
		"main/p.md":                                        true,
		"main/_assets/tagged.md":                           false,
		"main/_assets/tagged-crlf.md":                      false,
		"main/_assets/plain.md":                            true,
		"main/_assets/gone.md":                             true,
		"main/quince:tagged.md":                            false,
		"main/quince:gone.md":                              true,
		"main/_assets/beside.pdf":                          true, // the tag is its neighbour's
		"main/_assets/beside.pdf.md":                       false,
		"main/_assets/Capitals.MD":                         false,
		"main/_assets/Plain.MD":                            true,
		"main/_assets/Gone.MD":                             true,
		"main/Capitals.MD":                                 false,
		"main/_tasks/files/" + id + "/_assets/plain.md":    true,
		"main/_tasks/files/" + id + "/_assets/tagged.md":   false,
	} {
		if !cn.ShownAt(past, false)("", path) {
			t.Errorf("%s isn't shown without sharing mode", path)
		}
		if got := cn.ShownAt(past, true)("", path); got != shared {
			t.Errorf("%s in sharing mode: shown %v, want %v", path, got, shared)
		}
	}
}
