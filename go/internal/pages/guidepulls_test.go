package pages

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// A page's rename re-points the links to it, the guide's too: one in a
// line "@[x](../ops/a.md)/../../../main/diary.md" leads out of the wiki
// and pulls in nothing; renamed one folder deeper it would reach the
// diary. Such a line pulls nothing at all, and the rename adds no pull.
func TestAPagesRenameMakesTheGuidePullNothingNew(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, true, map[string]string{layouttest.Space("ops", "a.md"): "# A\n"})
	ph := sharedtest.HoldPages(t, cn)
	dana := access.AsUser("dana")
	line := "@[x](../ops/a.md)/../../../main/diary.md"
	if err := cn.CreatePageOp(ph, dana, "main/wiki-guide", "# Guide\n\n"+line+"\n", ""); err != nil {
		t.Fatalf("dana writes the guide's line: %v", err)
	}
	_, _, _ = cn.RenamePageOp(ph, dana, layouttest.Space("ops", "a"), layouttest.Space("ops", "b/c"), "", "yes")
	if pullsDiary(cn) {
		guide, _ := accesstest.DataFile(t, cn.Access, "main/wiki-guide.md")
		t.Errorf("a page's rename made the wiki's guide pull in the main space's diary: %q", guide)
	}
}

// The same through a folder's move: the link's page moves with its folder
// one folder deeper.
func TestAFoldersMoveMakesTheGuidePullNothingNew(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, true, map[string]string{layouttest.Space("ops", "x/a.md"): "# A\n"})
	ph := sharedtest.HoldPages(t, cn)
	dana := access.AsUser("dana")
	line := "@[x](../ops/x/a.md)/../../../../main/diary.md"
	if err := cn.CreatePageOp(ph, dana, "main/wiki-guide", "# Guide\n\n"+line+"\n", ""); err != nil {
		t.Fatalf("dana writes the guide's line: %v", err)
	}
	_, _, _, _ = cn.MoveFolderOp(ph, dana, layouttest.Space("ops", "x"), layouttest.Space("ops", "y/z"), "", "yes")
	if pullsDiary(cn) {
		guide, _ := accesstest.DataFile(t, cn.Access, "main/wiki-guide.md")
		t.Errorf("a folder's move made the wiki's guide pull in the main space's diary: %q", guide)
	}
}

// The guides at the top pull in each other (AGENTS.md pulls in CLAUDE.md,
// which pulls in wiki-guide, which pulls in notes/style): every one of
// them is read from the top, so notes/style is one step away and its lines
// are read, whatever pulls it in deeper. dana's line "@../diary.md" in it
// is refused as she writes it, and a delete of a guide (AGENTS.md here)
// can only make the guide pull in less.
func TestADeleteMakesTheGuidePullNothingNew(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, true, map[string]string{"main/wiki-guide.md": "# Guide\n\n@notes/style.md\n", "main/notes/style.md": "# Style\n"})
	ph := sharedtest.HoldPages(t, cn)
	dana := access.AsUser("dana")
	for _, step := range []struct{ slug, text string }{{"main/AGENTS", "# A\n\n@CLAUDE.md\n"}, {"main/CLAUDE", "# C\n\n@wiki-guide.md\n"}} {
		if err := cn.CreatePageOp(ph, dana, step.slug, step.text, ""); err != nil {
			t.Fatalf("%s: %v", step.slug, err)
		}
	}
	_, _, _, err := cn.ChangePageOp(ph, dana, "main/notes/style", "Edit", "", func(old string) (string, error) { return old + "\n@../diary.md\n", nil })
	if pullsDiary(cn) {
		t.Fatal("dana's line in notes/style pulls in the diary")
	}
	if err == nil {
		t.Error("dana's line in notes/style, read from the top, isn't refused")
	}
	// The line written by hand, which a guide holds then as it may: the
	// delete leaves the guide pulling in what it did, or less.
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "notes", "style.md"), []byte("# Style\n\n@../diary.md\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	anew := func() map[string]bool {
		cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "main", "wiki-guide.md")})
		return cn.WikiGuidePulls()
	}
	before := anew()
	if !before["main/diary"] {
		t.Fatal("the line written by hand isn't read")
	}
	if _, err := cn.DeletePageOp(ph, dana, "main/AGENTS", ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	for slug := range anew() {
		if !before[slug] {
			t.Errorf("the delete made the guide pull in %s", slug)
		}
	}
}

// A note appended to a page gets a heading that dana chooses, and the
// links to the note point at that section from then on, the guide's link
// too. A heading with line breaks put a line "@diary.md" of its own into
// the guide's re-pointed link: a write of the guide no check saw. Every
// page an operation writes is asked together, so the append is refused
// and nothing is written.
func TestANotesAppendMakesTheGuidePullNothingNew(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, true, map[string]string{layouttest.Space("ops", "t.md"): "# T\n"})
	ph := sharedtest.HoldPages(t, cn)
	dana := access.AsUser("dana")
	note, err := cn.CreateQuicknote(ph, dana, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.CreatePageOp(ph, dana, "main/wiki-guide", "# Guide\n\nSee [["+note+"]].\n", ""); err != nil {
		t.Fatalf("dana writes the guide's link: %v", err)
	}
	guide, _ := accesstest.DataFile(t, cn.Access, "main/wiki-guide.md")
	page, _ := accesstest.DataFile(t, cn.Access, layouttest.Space("ops", "t.md"))
	err = pullsSaidYes(func(yes string) error {
		_, _, _, err := cn.AppendQuicknote(ph, dana, note, layouttest.Space("ops", "t"), "x\n@diary.md\ny", "", yes)
		return err
	})
	guideNow, _ := accesstest.DataFile(t, cn.Access, "main/wiki-guide.md")
	pageNow, _ := accesstest.DataFile(t, cn.Access, layouttest.Space("ops", "t.md"))
	if pullsDiary(cn) {
		t.Errorf("a note's append made the wiki's guide pull in the main space's diary: %q", guideNow)
	}
	if err == nil || guideNow != guide || pageNow != page || !x3PageThere(t, cn, note) {
		t.Errorf("the append isn't refused with nothing written: %v", err)
	}
}

// pullsSaidYes: what write answers once the question it asks (a move or an
// append into another space) has its yes: what refuses it is then the
// guide's check, never the question unasked, whose yes a member could give.
func pullsSaidYes(write func(yes string) error) error {
	err := write("")
	if yes := sharedtest.DigestOf(err); yes != "" {
		return write(yes)
	}
	return err
}

// Every door that writes pages writes them through one (LandFiles), which
// asks what the wiki's guide pulls in after all the operation writes: dana
// (an admin outside the main space) can't make it pull in the diary by any
// of them, and a refused write writes nothing. The moves are tried with
// their checks skipped too (MovePage, MoveFolder): the write itself refuses.
func TestEveryPageWriteAsksWhatTheGuidePullsIn(t *testing.T) {
	t.Parallel()
	dana := access.AsUser("dana")
	guide := "# Guide\n\n@notes/style.md\n@notes/x.md\n@notes/f/q.md\n"
	added := guide + "@diary.md\n"
	for name, write := range map[string]func(ph shared.PagesHeld, cn *Pages) error{
		"a new guide at the top": func(ph shared.PagesHeld, cn *Pages) error {
			return cn.CreatePageOp(ph, dana, "main/CLAUDE", "# C\n\n@diary.md\n", "")
		},
		"a new page the guide pulls in": func(ph shared.PagesHeld, cn *Pages) error {
			return cn.CreatePageOp(ph, dana, "main/notes/x", "# X\n\n@../diary.md\n", "")
		},
		"a replace": func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.ReplacePagesOp(ph, dana, []PageNewText{{Slug: "main/wiki-guide", Text: added}}, "Replace", "main/wiki-guide")
			return err
		},
		"an edit": func(ph shared.PagesHeld, cn *Pages) error {
			_, _, _, err := cn.ChangePageOp(ph, dana, "main/notes/style", "Edit", "", func(old string) (string, error) { return old + "@../diary.md\n", nil })
			return err
		},
		"the editor's save": func(ph shared.PagesHeld, cn *Pages) error {
			return cn.WriteDraft(ph, dana, draftSaveRead(cn, "main/wiki-guide"), added, true)
		},
		"the editor's draft": func(ph shared.PagesHeld, cn *Pages) error {
			return cn.WriteDraft(ph, dana, draftSaveRead(cn, "main/wiki-guide"), added, false)
		},
		"an edit set aside": func(ph shared.PagesHeld, cn *Pages) error {
			return cn.SetAsideOp(ph, dana, draftSaveRead(cn, "main/wiki-guide"), added, guide)
		},
		"a rename": func(ph shared.PagesHeld, cn *Pages) error {
			return pullsSaidYes(func(yes string) error {
				_, _, err := cn.RenamePageOp(ph, dana, layouttest.Space("ops", "p"), "main/notes/x", "", yes)
				return err
			})
		},
		"a rename, its checks skipped": func(ph shared.PagesHeld, cn *Pages) error {
			from := layouttest.Space("ops", "p")
			return pullsSaidYes(func(yes string) error {
				_, err := cn.MovePage(ph, dana, cn.SafePath(from), cn.SafePath("main/notes/x"), from, "main/notes/x", "Rename", nil, cn.movedAcross(false, from, "main/notes/x"), yes)
				return err
			})
		},
		"a folder's move": func(ph shared.PagesHeld, cn *Pages) error {
			return pullsSaidYes(func(yes string) error {
				_, _, _, err := cn.MoveFolderOp(ph, dana, layouttest.Space("ops", "f"), "main/notes/f", "", yes)
				return err
			})
		},
		"a folder's move, its checks skipped": func(ph shared.PagesHeld, cn *Pages) error {
			from := layouttest.Space("ops", "f")
			return pullsSaidYes(func(yes string) error {
				_, _, err := cn.moveFolder(ph, dana, from, "main/notes/f", "Move", yes, nil, cn.movedAcross(true, from, "main/notes/f"))
				return err
			})
		},
		"a note moved into the wiki": func(ph shared.PagesHeld, cn *Pages) error {
			text := "# Idea\n\n@../diary.md\n"
			note, err := cn.CreateQuicknote(ph, dana, "idea", &text, "")
			if err != nil {
				return nil
			}
			return pullsSaidYes(func(yes string) error {
				_, _, err := cn.MoveQuicknote(ph, dana, note, "main/notes", "x", false, "", yes)
				return err
			})
		},
		"a note appended to a page the guide pulls in": func(ph shared.PagesHeld, cn *Pages) error {
			text := "@../diary.md\n"
			note, err := cn.CreateQuicknote(ph, dana, "idea", &text, "")
			if err != nil {
				return nil
			}
			return pullsSaidYes(func(yes string) error {
				_, _, _, err := cn.AppendQuicknote(ph, dana, note, "main/notes/style", "Idea", "", yes)
				return err
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			cn := pullsWiki(t, true, map[string]string{
				"main/wiki-guide.md": guide, "main/notes/style.md": "# Style\n",
				layouttest.Space("ops", "p.md"): "# P\n\n@../diary.md\n", layouttest.Space("ops", "f/q.md"): "# Q\n\n@../../diary.md\n",
			})
			ph := sharedtest.HoldPages(t, cn)
			before := map[string]string{}
			for _, rel := range []string{"main/wiki-guide.md", "main/notes/style.md", "main/notes/x.md", "main/notes/f/q.md", "main/CLAUDE.md", layouttest.Space("ops", "p.md"), layouttest.Space("ops", "f/q.md")} {
				before[rel], _ = accesstest.DataFile(t, cn.Access, rel)
			}
			err := write(ph, cn)
			if pullsDiary(cn) {
				t.Fatalf("the guide pulls in the diary: %v", err)
			}
			if _, asked := moveAsked(err); err == nil || asked {
				t.Errorf("not refused: %v", err)
			}
			for rel, text := range before {
				if now, _ := accesstest.DataFile(t, cn.Access, rel); now != text {
					t.Errorf("%s written: %q, was %q", rel, now, text)
				}
			}
		})
	}
}

// Set aside after a conflict on the wiki's guide: dana's text (mine) is
// committed, then the guide is put back as it is (theirs). The guide pulls
// in the diary by the owner's line, which dana's text doesn't hold.
// Putting the guide back as it was adds nothing: both writes are asked as
// one, against the guide as it was before, so neither is refused and the
// guide isn't left with dana's text.
func TestSettingAsideAnEditOfTheGuidePutsItBack(t *testing.T) {
	t.Parallel()
	theirs := "# Guide\n\n@diary.md\n\nThe owner's words.\n"
	cn := pullsWiki(t, true, map[string]string{"main/wiki-guide.md": theirs})
	ph := sharedtest.HoldPages(t, cn)
	dana := access.AsUser("dana")
	if err := cn.SetAsideOp(ph, dana, draftSaveRead(cn, "main/wiki-guide"), "# Guide\n\nDana's words.\n", theirs); err != nil {
		t.Errorf("set aside refused: %v", err)
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/wiki-guide.md"); got != theirs {
		t.Errorf("the guide after Set aside: %q, want it back as it was", got)
	}
	if log := x3Subjects(t, cn); len(log) < 2 || log[0] != "dana Reload main/wiki-guide" || log[1] != "dana Set aside an edit of main/wiki-guide" {
		t.Errorf("history: %q", log)
	}
}

// A refused operation commits nothing: not the text a page held
// uncommitted (keepPending), nor another user's draft (CommitOthersDrafts),
// which an operation commits first only once it may be made. The owner
// keeps a draft of a page; dana's appends to a page that isn't there and
// under a heading the page has, her Keep mine of the guide with a line
// that pulls in the diary, and her moves the guide's check refuses
// (tried with the moves' own checks skipped, so the write's check
// refuses), leave the history as it was.
func TestARefusedOperationCommitsNothing(t *testing.T) {
	t.Parallel()
	dana := access.AsUser("dana")
	for name, write := range map[string]func(ph shared.PagesHeld, cn *Pages, note string) error{
		"an append to no page": func(ph shared.PagesHeld, cn *Pages, note string) error {
			_, _, _, err := cn.AppendQuicknote(ph, dana, note, layouttest.Space("ops", "none"), "Idea", "", "")
			return err
		},
		"an append under a heading the page has": func(ph shared.PagesHeld, cn *Pages, note string) error {
			_, _, _, err := cn.AppendQuicknote(ph, dana, note, layouttest.Space("ops", "p"), "Idea", "", "")
			return err
		},
		"Keep mine after a conflict": func(ph shared.PagesHeld, cn *Pages, _ string) error {
			cur, _ := accesstest.DataFile(t, cn.Access, "main/wiki-guide.md")
			return cn.KeepMineOp(ph, dana, draftSaveRead(cn, "main/wiki-guide"), cur+"@diary.md\n")
		},
		"a rename": func(ph shared.PagesHeld, cn *Pages, _ string) error {
			return pullsSaidYes(func(yes string) error {
				_, _, err := cn.RenamePageOp(ph, dana, layouttest.Space("ops", "q"), "main/notes/x", "", yes)
				return err
			})
		},
		"a rename, its checks skipped": func(ph shared.PagesHeld, cn *Pages, _ string) error {
			from := layouttest.Space("ops", "q")
			return pullsSaidYes(func(yes string) error {
				_, err := cn.MovePage(ph, dana, cn.SafePath(from), cn.SafePath("main/notes/x"), from, "main/notes/x", "Rename", nil, cn.movedAcross(false, from, "main/notes/x"), yes)
				return err
			})
		},
		"a folder's move, its checks skipped": func(ph shared.PagesHeld, cn *Pages, _ string) error {
			from := layouttest.Space("ops", "f")
			return pullsSaidYes(func(yes string) error {
				_, _, err := cn.moveFolder(ph, dana, from, "main/notes/f", "Move", yes, nil, cn.movedAcross(true, from, "main/notes/f"))
				return err
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			cn := pullsWiki(t, true, map[string]string{
				"main/wiki-guide.md": "# Guide\n\n@notes/x.md\n@notes/f/r.md\n", "main/notes/a.md": "# A\n",
				layouttest.Space("ops", "p.md"): "# P\n\n## Idea\n", layouttest.Space("ops", "q.md"): "# Q\n\n@../diary.md\n",
				layouttest.Space("ops", "f/r.md"): "# R\n\n@../../diary.md\n",
			})
			ph := sharedtest.HoldPages(t, cn)
			text := "An idea.\n"
			note, err := cn.CreateQuicknote(ph, dana, "idea", &text, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := cn.WriteDraft(ph, access.AsUser("owner"), draftSaveRead(cn, "main/notes/a"), "# A\n\nThe owner's draft.\n", false); err != nil {
				t.Fatal(err)
			}
			x3Draft(t, cn, layouttest.Space("ops", "q.md"), "# Q\n\n@../diary.md\n\nNot in git yet.\n")
			x3Draft(t, cn, layouttest.Space("ops", "f/r.md"), "# R\n\n@../../diary.md\n\nNot in git yet.\n")
			x3Draft(t, cn, "main/wiki-guide.md", "# Guide\n\n@notes/x.md\n@notes/f/r.md\n\nNot in git yet.\n")
			head, said := accesstest.Head(t, cn.Access), len(x3Subjects(t, cn))
			err = write(ph, cn, note)
			if _, asked := moveAsked(err); err == nil || asked {
				t.Fatalf("not refused: %v", err)
			}
			if now := accesstest.Head(t, cn.Access); now != head {
				t.Errorf("committed: %q", x3Subjects(t, cn)[:len(x3Subjects(t, cn))-said])
			}
		})
	}
}
