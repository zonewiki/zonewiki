package content

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// A space deleted for good uncovers nothing: who was in another space
// alone, and read Zonewiki's words for a change in both, reads neither its
// message nor its source once the other half of it is gone, in Changes nor
// in the page's history; who wrote it and when stays, and a change in
// their space alone reads as before.
func TestSpaceErasedSQLiteUncoversNoMessage(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("on git another store's part of a change has words of its own")
	}
	cn := testContent(t, nil)
	cn.Cfg.Caps = storetest.OpenerInUse().Caps
	cn.PageStore()
	accesstest.TakeConfig(t, cn.Access, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("dan", ""))
	accesstest.WriteSpace(t, cn.Access, "garden", "members = alice:owns, bob:writes\n")
	land := func(msg string, ws ...storage.Write) {
		t.Helper()
		if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: commitwords.Subject(msg), Writes: ws}); err != nil {
			t.Fatal(err)
		}
	}
	text := func(rel, text string) storage.Write { return storage.Write{Rel: rel, Text: &text} }
	const secret = "Eve is fired in March"
	marks := "\n\nAssistant: claude\nSource: a letter of " + secret
	land("Plain words", text("main/notes.md", "# N\n"), text("main/in.md", "# I\n"))
	land(secret+marks, text("garden/plan.md", "# P\n"), text("main/notes.md", "# 2\n"))
	land(secret+", in"+marks, storage.Write{Rel: "garden/in.md", From: "main/in.md"})
	land(secret+", out"+marks, storage.Write{Rel: "main/plan.md", From: "garden/plan.md"})
	land("Plain again", text("main/notes.md", "# 3\n"))

	dan := access.AsUser("dan")
	read := func(at string) (authors []string) {
		t.Helper()
		var said []string
		for _, e := range plaintest.Must(cn.WikiChanges(dan, history.ChangesOf{}, 50)) {
			said = append(said, e.Msg+"|"+e.Source+"|"+e.Assistant)
			authors = append(authors, e.Sha.String()+" "+e.Author+" "+e.Time)
		}
		for _, rel := range []string{"main/notes.md", "main/plan.md"} {
			log := plaintest.Must(cn.PageLog(dan, false, filepath.Join(cn.Cfg.Data, rel)))
			if len(log) == 0 {
				t.Errorf("%s: %s has no history", at, rel)
			}
			for _, e := range log {
				said = append(said, e.Msg+"|"+e.Source+"|"+e.Assistant)
			}
		}
		if all := strings.Join(said, "\n"); strings.Contains(all, "Eve") || strings.Contains(all, "garden") || !strings.Contains(all, "Plain words") || !strings.Contains(all, "Plain again") {
			t.Errorf("%s, dan reads:\n%s", at, all)
		}
		return authors
	}
	was := read("before")
	si, err := cn.WriteSpaceIntent(store.SpaceIntent{User: "alice", Key: "garden", Direction: store.SpaceErase, Erase: &store.SpaceErased{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.EraseSpaceStore(si.ID); err != nil {
		t.Fatal(err)
	}
	if now := read("after"); len(was) != 5 || !slices.Equal(now, was) {
		t.Errorf("who and when: %q\nwas %q", now, was)
	}
}
