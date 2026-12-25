package pages

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// The version that made a page reads Created in its history, though the
// editor's save commits it as any other (a page begun from a red link:
// auto-saved, then Done), and so does an auto-save committed for its
// writer; what came after reads Edited, and the page renamed keeps both.
func TestAPagesFirstVersionReadsCreatedOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		cn, alice := wiki(t, nil), access.AsUser("alice")
		ph := sharedtest.HoldPages(t, cn)
		save := func(slug, text string, done bool) {
			t.Helper()
			if err := cn.WriteDraft(ph, alice, draftSaveRead(cn, slug), text, done); err != nil {
				t.Fatal(err)
			}
		}
		save("main/shed", "# Shed\n", false)
		save("main/shed", "# Shed\n", true) // Done with nothing new since
		save("main/shed", "# Shed\n\nMore.\n", true)
		save("main/barn", "# Barn\n", true) // Done with no auto-save before
		save("main/left", "# Left\n", false)
		if _, err := cn.KeepPending(ph, cn.PagePathKey("main/left"), "main/left"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := cn.RenamePageOp(ph, alice, "main/shed", "main/hut", "", ""); err != nil {
			t.Fatal(err)
		}
		// Moved by hand in a commit with an edit's words: it made no page.
		save("main/sty", "# Sty\n", true)
		if text, msg := "# Sty\n", "Update main/pen"; storetest.KeptWhole() {
			accesstest.LandByHand(t, cn.Access, "alice", msg, []storage.Write{{Rel: "main/pen.md", From: "main/sty.md"}})
		} else {
			accesstest.ByHand(t, cn.Access, "main/sty.md", nil)
			accesstest.ByHand(t, cn.Access, "main/pen.md", &text)
			storetest.Commit(t, cn.Store, "alice", msg, filepath.Join(cn.Cfg.Data, "main/sty.md"), filepath.Join(cn.Cfg.Data, "main/pen.md"))
		}
		for slug, want := range map[string][]string{
			"main/hut":  {"Renamed from “main/shed”", "Edited", "Created"},
			"main/barn": {"Created"},
			"main/left": {"Created"},
			"main/pen":  {"Edited", "Created"},
		} {
			log := must(cn.PageLog(alice, false, cn.PagePathKey(slug)))
			var got []string
			for _, e := range log {
				got = append(got, history.VersionLabel(e, log))
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: %q, want %q", slug, got, want)
			}
		}
	})
}
