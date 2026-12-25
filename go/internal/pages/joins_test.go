package pages

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// joinsEditorSave: the editor's save of text to slug by its hash, as an
// editor that loaded the page now sends it (resting on the text: its
// hash checked, ChangedSince).
func joinsEditorSave(t *testing.T, cn *Pages, slug, text string) *EditorSave {
	t.Helper()
	s, err := cn.EditorRead(slug)
	if err != nil {
		t.Fatal(err)
	}
	s.Text = text
	if s.Current != nil {
		s.FileHash = mdtext.ContentHash(*s.Current)
	}
	if s.ChangedSince() {
		t.Fatal("the page changed between the read and the save")
	}
	return s
}

// joinsSave: user's auto-save (commit false) or Done (true) of text to
// slug, resting on the page as it is (joinsEditorSave).
func joinsSave(t *testing.T, cn *Pages, ph shared.PagesHeld, user, slug, text string, commit bool) {
	t.Helper()
	if err := cn.WriteDraft(ph, access.AsUser(user), joinsEditorSave(t, cn, slug, text), text, commit); err != nil {
		t.Fatalf("%s's save of %s: %v", user, slug, err)
	}
}

// joinsLog: rel's versions, newest first, each "author: message" and
// " with a, b" where it names co-writers.
func joinsLog(t *testing.T, cn *Pages, rel string) []string {
	t.Helper()
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range log {
		line := e.Author + ": " + e.Msg
		if len(e.With) > 0 {
			line += " with " + strings.Join(e.With, ", ")
		}
		out = append(out, line)
	}
	return out
}

// joinsWriters: the writers of rel's draft ("error" where they can't be
// read).
func joinsWriters(cn *Pages, rel string) []string {
	d, err := cn.Draft(rel)
	if err != nil {
		return []string{"error"}
	}
	return d.Writers
}

// joinsOnWiki: run on importOpContent with the page p (committed),
// held. Git's store alone: pages' tests have no SQLite store under the
// tag (content's joins_test.go runs the version's co-writers on both).
func joinsOnWiki(t *testing.T, run func(t *testing.T, cn *Pages, ph shared.PagesHeld)) {
	t.Helper()
	cn := importOpContent(t)
	t.Cleanup(func() { cn.ForgetDrafts("main/p.md", "main/q.md") })
	pastContentCommitPage(t, cn, "main/p.md", "# P\n\n- [ ] a\n", "Create p")
	run(t, cn, sharedtest.HoldPages(t, cn))
}

// Alice and bob saving p in turns from their editors make one draft of
// both, no version between; alice's Done then makes one version, hers,
// naming bob as co-writer.
func TestJoinsSavesInTurnsMakeOneVersionNamingBoth(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		before := joinsLog(t, cn, "main/p.md")
		joinsSave(t, cn, ph, "bob", "main/p", "# P\n\n- [ ] a\n\nbob's\n", false)
		joinsSave(t, cn, ph, "alice", "main/p", "# P\n\nalice's\n\n- [ ] a\n\nbob's\n", false)
		joinsSave(t, cn, ph, "bob", "main/p", "# P\n\nalice's\n\n- [ ] a\n\nbob's, more\n", false)
		if got := joinsLog(t, cn, "main/p.md"); len(got) != len(before) {
			t.Fatalf("saves in turns made versions: %q", got[:len(got)-len(before)])
		}
		if got := joinsWriters(cn, "main/p.md"); !slices.Equal(got, []string{"alice", "bob"}) {
			t.Errorf("the draft's writers: %q, want alice then bob", got)
		}
		joinsSave(t, cn, ph, "alice", "main/p", "# P\n\nalice's, done\n\n- [ ] a\n\nbob's, more\n", true)
		got := joinsLog(t, cn, "main/p.md")
		if want := []string{"alice: Update main/p with bob"}; !slices.Equal(got[:len(got)-len(before)], want) {
			t.Errorf("Done's versions: %q, want %q", got[:len(got)-len(before)], want)
		}
	})
}

// Done that changes nothing names one of the draft's writers as author:
// the presser where they wrote in it, else its last writer, never one
// who wrote none of it.
func TestJoinsDoneThatChangesNothingNamesADraftsWriter(t *testing.T) {
	for _, c := range []struct{ presser, want string }{
		{"carol", "bob: Save main/p with alice"},
		{"alice", "alice: Update main/p with bob"},
	} {
		t.Run(c.presser, func(t *testing.T) {
			joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
				before := joinsLog(t, cn, "main/p.md")
				joinsSave(t, cn, ph, "alice", "main/p", "# P\n\nalice's\n", false)
				joinsSave(t, cn, ph, "bob", "main/p", "# P\n\nalice's\n\nbob's\n", false)
				joinsSave(t, cn, ph, c.presser, "main/p", accesstest.Text(cn.Access, "main/p.md"), true)
				got := joinsLog(t, cn, "main/p.md")
				if want := []string{c.want}; !slices.Equal(got[:len(got)-len(before)], want) {
					t.Errorf("Done's versions: %q, want %q", got[:len(got)-len(before)], want)
				}
			})
		})
	}
}

// joinsJoined: bob's draft of p was joined by alice's save, no version
// made since before: the writers bob then alice.
func joinsJoined(t *testing.T, cn *Pages, before []string) {
	t.Helper()
	if got := joinsLog(t, cn, "main/p.md"); len(got) != len(before) {
		t.Errorf("the save onto bob's draft made versions: %q", got[:len(got)-len(before)])
	}
	if got := joinsWriters(cn, "main/p.md"); !slices.Equal(got, []string{"bob", "alice"}) {
		t.Errorf("the draft's writers: %q, want bob then alice", got)
	}
}

// A section's save spliced into the page read (SpliceSent) rests on it:
// alice joins bob's draft, no version made.
func TestJoinsASectionSaveOntoAnothersDraftJoins(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		before := joinsLog(t, cn, "main/p.md")
		bobs := "# P\n\n## A\n\nbob's\n\n## B\n\nb\n"
		joinsSave(t, cn, ph, "bob", "main/p", bobs, false)
		s, err := cn.EditorRead("main/p")
		if err != nil {
			t.Fatal(err)
		}
		s.Section, s.Start, s.End = true, strings.Index(bobs, "## B"), len(bobs)
		s.Text, s.FileHash = "## B\n\nalice's\n", mdtext.ContentHash(bobs)
		content, _, _, _, ok := s.SpliceSent()
		if !ok {
			t.Fatal("the section's save isn't spliced")
		}
		if err := cn.WriteDraft(ph, access.AsUser("alice"), s, content, false); err != nil {
			t.Fatal(err)
		}
		joinsJoined(t, cn, before)
	})
}

// A save merged cleanly onto the page read (MergeSave) rests on it: alice,
// whose editor had the page before bob's draft, joins it, no version made.
func TestJoinsACleanMergeOntoAnothersDraftJoins(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		before := joinsLog(t, cn, "main/p.md")
		base := accesstest.Text(cn.Access, "main/p.md")
		joinsSave(t, cn, ph, "bob", "main/p", "# P\n\nbob's\n\n- [ ] a\n", false)
		s, err := cn.EditorRead("main/p")
		if err != nil {
			t.Fatal(err)
		}
		s.Text, s.FileHash = base+"\nalice's\n", cn.KeepGivenBase(base)
		m, ok := cn.MergeSave(s, access.AsUser("alice"))
		if !ok || !m.Clean {
			t.Fatalf("the merge: ok %v, clean %v", ok, m.Clean)
		}
		if err := cn.WriteDraft(ph, access.AsUser("alice"), s, m.Content, false); err != nil {
			t.Fatal(err)
		}
		joinsJoined(t, cn, before)
	})
}

// A tick onto bob's draft rests on the text read (TickRead): alice joins
// the draft, no version made.
func TestJoinsATickOntoAnothersDraftJoins(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		before := joinsLog(t, cn, "main/p.md")
		joinsSave(t, cn, ph, "bob", "main/p", "# P\n\n- [ ] a\n\nbob's\n", false)
		s, err := cn.TickRead("main/p")
		if err != nil {
			t.Fatal(err)
		}
		if err := cn.WriteDraft(ph, access.AsUser("alice"), s, strings.Replace(*s.Current, "[ ]", "[x]", 1), false); err != nil {
			t.Fatal(err)
		}
		if got := joinsLog(t, cn, "main/p.md"); len(got) != len(before) {
			t.Errorf("a tick onto bob's draft made versions: %q", got[:len(got)-len(before)])
		}
		if got := joinsWriters(cn, "main/p.md"); !slices.Equal(got, []string{"bob", "alice"}) {
			t.Errorf("the draft's writers: %q, want bob then alice", got)
		}
	})
}

// A save that names no hash (a script's) may not hold the text read: bob's
// draft is committed first as his, and the save is alice's alone; her
// next such save, onto her own draft, commits nothing.
func TestJoinsAHashlessSaveCommitsAnothersDraftFirst(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		before := joinsLog(t, cn, "main/p.md")
		joinsSave(t, cn, ph, "bob", "main/p", "# P\n\nbob's\n", false)
		alice := access.AsUser("alice")
		if err := cn.WriteDraft(ph, alice, draftSaveRead(cn, "main/p"), "# P\n\nalice's\n", false); err != nil {
			t.Fatal(err)
		}
		if err := cn.WriteDraft(ph, alice, draftSaveRead(cn, "main/p"), "# P\n\nalice's, more\n", false); err != nil {
			t.Fatal(err)
		}
		got := joinsLog(t, cn, "main/p.md")
		if want := []string{"bob: Save main/p"}; !slices.Equal(got[:len(got)-len(before)], want) {
			t.Errorf("the versions: %q, want %q", got[:len(got)-len(before)], want)
		}
		if got := joinsWriters(cn, "main/p.md"); !slices.Equal(got, []string{"alice"}) {
			t.Errorf("the draft's writers: %q, want alice alone", got)
		}
	})
}

// So is text of no writer known (a hand edit, or a draft whose writer a
// restart forgot): kept in a version before a hashless save writes over
// it, never taken into the save's draft.
func TestJoinsAHashlessSaveKeepsTextOfNoKnownWriter(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		before := joinsLog(t, cn, "main/p.md")
		if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main/p.md"), []byte("# P\n\nby hand\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := cn.WriteDraft(ph, access.AsUser("alice"), draftSaveRead(cn, "main/p"), "# P\n\nalice's\n", false); err != nil {
			t.Fatal(err)
		}
		got := joinsLog(t, cn, "main/p.md")
		if len(got)-len(before) != 1 || !strings.HasSuffix(got[0], ": Save main/p") {
			t.Errorf("the versions: %q, want the hand edit's Save main/p", got[:len(got)-len(before)])
		}
	})
}

// Where the writers can't be read (on git: the noted file unreadable), a
// save that names no hash writes nothing: never read as no other writer.
func TestJoinsAHashlessSaveWritesNothingWhereWritersCantBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 000")
	}
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		bobs := "# P\n\nbob's\n"
		joinsSave(t, cn, ph, "bob", "main/p", bobs, false)
		s := draftSaveRead(cn, "main/p")
		path := filepath.Join(cn.Cfg.Data, "main/p.md")
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		err := cn.WriteDraft(ph, access.AsUser("alice"), s, "# P\n\nalice's\n", false)
		if err := os.Chmod(path, 0o666); err != nil {
			t.Fatal(err)
		}
		if err == nil {
			t.Error("a hashless save onto writers that can't be read: written")
		}
		if got := accesstest.Text(cn.Access, "main/p.md"); got != bobs {
			t.Errorf("the page holds %q, want bob's %q", got, bobs)
		}
	})
}

// So where git can't list the files not in a version (KeepPending asks it
// before a hashless save writes): nothing written, never read as none.
func TestJoinsAHashlessSaveWritesNothingWhileGitCantListDrafts(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		bobs := "# P\n\nbob's\n"
		joinsSave(t, cn, ph, "bob", "main/p", bobs, false)
		s := draftSaveRead(cn, "main/p")
		plaintest.FailingGit(t, "status")
		if err := cn.WriteDraft(ph, access.AsUser("alice"), s, "# P\n\nalice's\n", false); err == nil {
			t.Error("a hashless save while git can't list the drafts: written")
		}
		if got := accesstest.Text(cn.Access, "main/p.md"); got != bobs {
			t.Errorf("the page holds %q, want bob's %q", got, bobs)
		}
	})
}

// A rename by bob commits a shared draft first, as the draft's (alice
// wrote in it too): of the page it moves, and of a page whose links it
// re-points.
func TestJoinsARenameCommitsASharedDraftFirst(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		pastContentCommitPage(t, cn, "main/q.md", "# Q\n\n[[p]]\n", "Create q")
		for _, slug := range []string{"main/p", "main/q"} {
			joinsSave(t, cn, ph, "alice", slug, accesstest.Text(cn.Access, slug+".md")+"\nalice's\n", false)
			joinsSave(t, cn, ph, "bob", slug, accesstest.Text(cn.Access, slug+".md")+"\nbob's\n", false)
		}
		if _, _, err := cn.RenamePageOp(ph, access.AsUser("bob"), "main/p", "main/r", "", "yes"); err != nil {
			t.Fatal(err)
		}
		for rel, want := range map[string]string{"main/r.md": "bob: Save main/p with alice", "main/q.md": "bob: Save main/q with alice"} {
			got := joinsLog(t, cn, rel)
			if len(got) < 2 || got[1] != want {
				t.Errorf("%s's versions: %q, want %q before the rename's", rel, got, want)
			}
		}
	})
}

// The other writer a merge names is the draft's last writer other than
// the saver.
func TestJoinsOtherAuthorIsTheLastOtherWriter(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		joinsSave(t, cn, ph, "bob", "main/p", "# P\n\nbob's\n", false)
		joinsSave(t, cn, ph, "alice", "main/p", "# P\n\nalice's\n", false)
		path := filepath.Join(cn.Cfg.Data, "main/p.md")
		for user, want := range map[string]string{"alice": "bob", "bob": "alice", "vera": "alice"} {
			if got := cn.OtherAuthor(path, user); got != want {
				t.Errorf("the other author for %s: %q, want %q", user, got, want)
			}
		}
	})
}

// A new page's stale save finds the page's text its user's own only where
// they wrote last: bob's lines after alice's are a conflict for her. Bob's
// stale save doesn't rest on the text (alice's lines were never in a
// version): the shared draft is committed first, as bob's with alice.
func TestJoinsOwnNewPageIsTheLastWriters(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		before := joinsLog(t, cn, "main/p.md")
		joinsSave(t, cn, ph, "alice", "main/p", "# P\n\nalice's\n", false)
		joinsSave(t, cn, ph, "bob", "main/p", "# P\n\nalice's\n\nbob's\n", false)
		s := draftSaveRead(cn, "main/p")
		s.Text = "# P\n\nbob's, stale\n"
		if cn.OwnNewPage(s, "alice") || !cn.OwnNewPage(s, "bob") {
			t.Fatalf("own new page: alice %v, bob %v; want false, true", cn.OwnNewPage(s, "alice"), cn.OwnNewPage(s, "bob"))
		}
		if err := cn.WriteDraft(ph, access.AsUser("bob"), s, s.Text, false); err != nil {
			t.Fatal(err)
		}
		got := joinsLog(t, cn, "main/p.md")
		if want := []string{"bob: Save main/p with alice"}; !slices.Equal(got[:len(got)-len(before)], want) {
			t.Errorf("the versions: %q, want %q", got[:len(got)-len(before)], want)
		}
		if got := joinsWriters(cn, "main/p.md"); !slices.Equal(got, []string{"bob"}) {
			t.Errorf("the draft's writers: %q, want bob alone", got)
		}
	})
}

// Drafts with the same last writer and the same others, in another
// order, make one version: it names the same author and co-writers.
func TestJoinsKeepPendingPagesGroupsTheSameWritersInAnyOrder(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		pastContentCommitPage(t, cn, "main/q.md", "# Q\n", "Create q")
		for slug, order := range map[string][]string{"main/p": {"carol", "alice", "bob"}, "main/q": {"alice", "carol", "bob"}} {
			for _, user := range order {
				joinsSave(t, cn, ph, user, slug, accesstest.Text(cn.Access, slug+".md")+"\n"+user+"'s\n", false)
			}
		}
		at := func(rel string) string { return filepath.Join(cn.Cfg.Data, rel) }
		if n, err := cn.KeepPendingPages(ph, []string{at("main/p.md"), at("main/q.md")}, "two"); err != nil || n != 2 {
			t.Fatalf("kept %d, %v", n, err)
		}
		var shas []string
		for _, rel := range []string{"main/p.md", "main/q.md"} {
			log, err := cn.GitLog(at(rel), 1)
			if err != nil || len(log) == 0 {
				t.Fatalf("%s's log: %v", rel, err)
			}
			if log[0].Author != "bob" || !strings.HasPrefix(log[0].Msg, "Save two") {
				t.Errorf("%s's last version: %s: %s, want bob's Save two", rel, log[0].Author, log[0].Msg)
			}
			shas = append(shas, string(log[0].Sha.ID))
		}
		if shas[0] != shas[1] {
			t.Errorf("the same writers in another order made two versions: %q", shas)
		}
	})
}

// A write to many pages commits their drafts first one version per
// writer set, so none names a co-writer of a page it doesn't hold.
func TestJoinsKeepPendingPagesGroupsByWriterSet(t *testing.T) {
	joinsOnWiki(t, func(t *testing.T, cn *Pages, ph shared.PagesHeld) {
		pastContentCommitPage(t, cn, "main/q.md", "# Q\n", "Create q")
		joinsSave(t, cn, ph, "bob", "main/p", "# P\n\nbob's\n", false)
		joinsSave(t, cn, ph, "alice", "main/p", "# P\n\nalice's\n", false)
		joinsSave(t, cn, ph, "alice", "main/q", "# Q\n\nalice's\n", false)
		at := func(rel string) string { return filepath.Join(cn.Cfg.Data, rel) }
		if n, err := cn.KeepPendingPages(ph, []string{at("main/p.md"), at("main/q.md")}, "two"); err != nil || n != 2 {
			t.Fatalf("kept %d, %v", n, err)
		}
		for rel, want := range map[string]string{"main/p.md": "alice: Save two with bob", "main/q.md": "alice: Save two"} {
			if got := joinsLog(t, cn, rel); got[0] != want {
				t.Errorf("%s's last version: %q, want %q", rel, got[0], want)
			}
		}
	})
}
