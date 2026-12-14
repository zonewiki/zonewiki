package content

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// pullsWiki: a wiki whose main space is owner's alone (members =
// owner:owns), with dana an admin outside it, who owns the space ops (her
// group's),
// and the files given (by their paths from the wiki); with git where git.
// dana writes the wiki's guide, as every admin does, but must never make it
// pull in a page of the main space, diary.md among them.
func pullsWiki(t *testing.T, git bool, files map[string]string) *Content {
	t.Helper()
	cn, _ := configContent(t, entriesUser("owner", "")+entriesUser("dana", "role = admin\ngroups = ops\n")+"[group ops]\nowners = dana\n")
	if git {
		cn.Cfg.Caps.History = true
		if err := cn.GitSetup(); err != nil {
			t.Fatal(err)
		}
	}
	writeSpace(t, cn, place.MainSpaceFile, "members = owner:owns\n")
	writeSpace(t, cn, "ops", "members = dana:owns\n")
	files["diary.md"] = "# Diary\n\nsecret\n"
	rels := make([]string, 0, len(files))
	for rel, text := range files {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		rels = append(rels, rel)
	}
	storeMirrorA(t, cn, rels...) // and in the store, where it isn't git
	if git {
		if r := cn.RunGit("add", "-A"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		if r := cn.RunGit("commit", "-q", "-m", "The wiki's files"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	return cn
}

// pullsDiary: the wiki's guide pulls in the diary now, read anew, or dana
// (outside the main space) reads it.
func pullsDiary(cn *Content) bool {
	cn.GuidePulls.Lock()
	cn.GuidePulls.Slugs = nil
	cn.GuidePulls.Unlock()
	return cn.ReadGuidePulls(nil)["diary"] || cn.CanSee(access.AsUser("dana"), "diary") || cn.PlaceOf("diary").WikiGuide()
}

// wikiFile: the text of the file rel of the wiki, "" when it isn't there.
func wikiFile(cn *Content, rel string) string {
	if store.OpenStore != nil && strings.HasSuffix(rel, ".md") {
		text, _, _ := cn.PageStore().Read(context.Background(), strings.TrimSuffix(rel, ".md"))
		return text
	}
	b, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	return string(b)
}

// A tag's rename writes the pages whose embeds and task links name it: one
// of them the wiki's guide, with a line that leads into spaces/ through a
// task link's text ("@spaces/[/tasks?tag=old,a/..&z=/../../../diary.md").
// The rename spells the link anew (a / in its value escaped), which would
// leave one folder fewer before the line's ".."s and pull in the diary. A
// line with a "?" or "[" pulls nothing, and the rename adds no pull.
func TestATagsRenameMakesTheGuidePullNothingNew(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, false, map[string]string{"spaces/ops/p.md": "# P\n\n[[tasks: tag=old]]\n"})
	dana := access.AsUser("dana")
	line := "@spaces/[/tasks?tag=old,a/..&z=/../../../diary.md"
	if err := cn.CreatePageOp(dana, "wiki-guide", "# Guide\n\n"+line+"\n", ""); err != nil {
		t.Fatalf("dana writes the guide's line: %v", err)
	}
	if pullsDiary(cn) {
		t.Fatal("the line pulls in the diary as written")
	}
	_, _ = cn.RenameTagOp(dana, "old", "new", false, "")
	if pullsDiary(cn) {
		t.Errorf("a tag's rename made the wiki's guide pull in the main space's diary: %q", wikiFile(cn, "wiki-guide.md"))
	}
}

// A page's rename re-points the links to it, the guide's too: one in a
// line "@[x](spaces/ops/a.md)/../../../../diary.md" leads out of the wiki
// and pulls in nothing; renamed one folder deeper it would reach the
// diary. Such a line pulls nothing at all, and the rename adds no pull.
func TestAPagesRenameMakesTheGuidePullNothingNew(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, true, map[string]string{"spaces/ops/a.md": "# A\n"})
	dana := access.AsUser("dana")
	line := "@[x](spaces/ops/a.md)/../../../../diary.md"
	if err := cn.CreatePageOp(dana, "wiki-guide", "# Guide\n\n"+line+"\n", ""); err != nil {
		t.Fatalf("dana writes the guide's line: %v", err)
	}
	_, _, _ = cn.RenamePageOp(dana, "spaces/ops/a", "spaces/ops/b/c", "", "yes")
	if pullsDiary(cn) {
		t.Errorf("a page's rename made the wiki's guide pull in the main space's diary: %q", wikiFile(cn, "wiki-guide.md"))
	}
}

// The same through a folder's move: the link's page moves with its folder
// one folder deeper.
func TestAFoldersMoveMakesTheGuidePullNothingNew(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, true, map[string]string{"spaces/ops/x/a.md": "# A\n"})
	dana := access.AsUser("dana")
	line := "@[x](spaces/ops/x/a.md)/../../../../../diary.md"
	if err := cn.CreatePageOp(dana, "wiki-guide", "# Guide\n\n"+line+"\n", ""); err != nil {
		t.Fatalf("dana writes the guide's line: %v", err)
	}
	_, _, _, _ = cn.MoveFolderOp(dana, "spaces/ops/x", "spaces/ops/y/z", "", "yes")
	if pullsDiary(cn) {
		t.Errorf("a folder's move made the wiki's guide pull in the main space's diary: %q", wikiFile(cn, "wiki-guide.md"))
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
	cn := pullsWiki(t, true, map[string]string{"wiki-guide.md": "# Guide\n\n@notes/style.md\n", "notes/style.md": "# Style\n"})
	dana := access.AsUser("dana")
	for _, step := range []struct{ slug, text string }{{"AGENTS", "# A\n\n@CLAUDE.md\n"}, {"CLAUDE", "# C\n\n@wiki-guide.md\n"}} {
		if err := cn.CreatePageOp(dana, step.slug, step.text, ""); err != nil {
			t.Fatalf("%s: %v", step.slug, err)
		}
	}
	_, _, _, err := cn.ChangePageOp(dana, "notes/style", "Edit", "", func(old string) (string, error) { return old + "\n@../diary.md\n", nil })
	if pullsDiary(cn) {
		t.Fatal("dana's line in notes/style pulls in the diary")
	}
	if err == nil {
		t.Error("dana's line in notes/style, read from the top, isn't refused")
	}
	// The line written by hand, which a guide holds then as it may: the
	// delete leaves the guide pulling in what it did, or less.
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "notes", "style.md"), []byte("# Style\n\n@../diary.md\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	before := cn.ReadGuidePulls(nil)
	if _, err := cn.DeletePageOp(dana, "AGENTS", ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	for slug := range cn.ReadGuidePulls(nil) {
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
	cn := pullsWiki(t, true, map[string]string{"spaces/ops/t.md": "# T\n"})
	dana := access.AsUser("dana")
	note, err := cn.CreateQuicknote(dana, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.CreatePageOp(dana, "wiki-guide", "# Guide\n\nSee [["+note+"]].\n", ""); err != nil {
		t.Fatalf("dana writes the guide's link: %v", err)
	}
	guide, page := wikiFile(cn, "wiki-guide.md"), wikiFile(cn, "spaces/ops/t.md")
	_, _, _, err = cn.AppendQuicknote(dana, note, "spaces/ops/t", "x\n@diary.md\ny", "")
	if pullsDiary(cn) {
		t.Errorf("a note's append made the wiki's guide pull in the main space's diary: %q", wikiFile(cn, "wiki-guide.md"))
	}
	if err == nil || wikiFile(cn, "wiki-guide.md") != guide || wikiFile(cn, "spaces/ops/t.md") != page || !pagefiles.Exists(cn.SafePath(note)) {
		t.Errorf("the append isn't refused with nothing written: %v", err)
	}
}

// Every door that writes pages writes them through one (landFiles), which
// asks what the wiki's guide pulls in after all the operation writes: dana
// (an admin outside the main space) can't make it pull in the diary by any
// of them, and a refused write writes nothing. The moves are tried with
// their checks skipped too (movePage, MoveFolder): the write itself refuses.
func TestEveryPageWriteAsksWhatTheGuidePullsIn(t *testing.T) {
	t.Parallel()
	dana := access.AsUser("dana")
	guide := "# Guide\n\n@notes/style.md\n@notes/x.md\n@notes/f/q.md\n"
	added := guide + "@diary.md\n"
	for name, write := range map[string]func(cn *Content) error{
		"a new guide at the top": func(cn *Content) error { return cn.CreatePageOp(dana, "CLAUDE", "# C\n\n@diary.md\n", "") },
		"a new page the guide pulls in": func(cn *Content) error {
			return cn.CreatePageOp(dana, "notes/x", "# X\n\n@../diary.md\n", "")
		},
		"a replace": func(cn *Content) error {
			_, _, err := cn.ReplacePagesOp(dana, []PageNewText{{Slug: "wiki-guide", Text: added}}, "Replace", "wiki-guide")
			return err
		},
		"an edit": func(cn *Content) error {
			_, _, _, err := cn.ChangePageOp(dana, "notes/style", "Edit", "", func(old string) (string, error) { return old + "@../diary.md\n", nil })
			return err
		},
		"the editor's save": func(cn *Content) error {
			return cn.WriteDraft(dana, draftSaveRead(cn, "wiki-guide"), added, true)
		},
		"the editor's draft": func(cn *Content) error {
			return cn.WriteDraft(dana, draftSaveRead(cn, "wiki-guide"), added, false)
		},
		"an edit set aside": func(cn *Content) error { return cn.SetAsideOp(dana, draftSaveRead(cn, "wiki-guide"), added, guide) },
		"a rename": func(cn *Content) error {
			_, _, err := cn.RenamePageOp(dana, "spaces/ops/p", "notes/x", "", "")
			return err
		},
		"a rename, its checks skipped": func(cn *Content) error {
			_, err := cn.movePage(dana, cn.SafePath("spaces/ops/p"), cn.SafePath("notes/x"), "spaces/ops/p", "notes/x", "Rename", nil)
			return err
		},
		"a folder's move": func(cn *Content) error {
			_, _, _, err := cn.MoveFolderOp(dana, "spaces/ops/f", "notes/f", "", "")
			return err
		},
		"a folder's move, its checks skipped": func(cn *Content) error {
			_, _, err := cn.MoveFolder(dana, "spaces/ops/f", "notes/f", "Move", nil)
			return err
		},
		"a note moved into the wiki": func(cn *Content) error {
			text := "# Idea\n\n@../diary.md\n"
			note, err := cn.CreateQuicknote(dana, "idea", &text, "")
			if err != nil {
				return nil
			}
			_, _, err = cn.MoveQuicknote(dana, note, "notes", "x", false, "", "")
			return err
		},
		"a note appended to a page the guide pulls in": func(cn *Content) error {
			text := "@../diary.md\n"
			note, err := cn.CreateQuicknote(dana, "idea", &text, "")
			if err != nil {
				return nil
			}
			_, _, _, err = cn.AppendQuicknote(dana, note, "notes/style", "Idea", "")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			cn := pullsWiki(t, true, map[string]string{
				"wiki-guide.md": guide, "notes/style.md": "# Style\n",
				"spaces/ops/p.md": "# P\n\n@../diary.md\n", "spaces/ops/f/q.md": "# Q\n\n@../../diary.md\n",
			})
			before := map[string]string{}
			for _, rel := range []string{"wiki-guide.md", "notes/style.md", "notes/x.md", "notes/f/q.md", "CLAUDE.md", "spaces/ops/p.md", "spaces/ops/f/q.md"} {
				before[rel] = wikiFile(cn, rel)
			}
			err := write(cn)
			if pullsDiary(cn) {
				t.Fatalf("the guide pulls in the diary: %v", err)
			}
			if err == nil {
				t.Error("not refused")
			}
			for rel, text := range before {
				if now := wikiFile(cn, rel); now != text {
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
	cn := pullsWiki(t, true, map[string]string{"wiki-guide.md": theirs})
	dana := access.AsUser("dana")
	if err := cn.SetAsideOp(dana, draftSaveRead(cn, "wiki-guide"), "# Guide\n\nDana's words.\n", theirs); err != nil {
		t.Errorf("set aside refused: %v", err)
	}
	if got := wikiFile(cn, "wiki-guide.md"); got != theirs {
		t.Errorf("the guide after Set aside: %q, want it back as it was", got)
	}
	if log := cn.RunGit("log", "--format=%s").Stdout; !strings.HasPrefix(log, "Reload wiki-guide\nSet aside an edit of wiki-guide\n") {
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
	for name, write := range map[string]func(cn *Content, note string) error{
		"an append to no page": func(cn *Content, note string) error {
			_, _, _, err := cn.AppendQuicknote(dana, note, "spaces/ops/none", "Idea", "")
			return err
		},
		"an append under a heading the page has": func(cn *Content, note string) error {
			_, _, _, err := cn.AppendQuicknote(dana, note, "spaces/ops/p", "Idea", "")
			return err
		},
		"Keep mine after a conflict": func(cn *Content, _ string) error {
			cur := wikiFile(cn, "wiki-guide.md")
			return cn.KeepMineOp(dana, draftSaveRead(cn, "wiki-guide"), cur+"@diary.md\n")
		},
		"a rename": func(cn *Content, _ string) error {
			_, _, err := cn.RenamePageOp(dana, "spaces/ops/q", "notes/x", "", "")
			return err
		},
		"a rename, its checks skipped": func(cn *Content, _ string) error {
			_, err := cn.movePage(dana, cn.SafePath("spaces/ops/q"), cn.SafePath("notes/x"), "spaces/ops/q", "notes/x", "Rename", nil)
			return err
		},
		"a folder's move, its checks skipped": func(cn *Content, _ string) error {
			_, _, err := cn.MoveFolder(dana, "spaces/ops/f", "notes/f", "Move", nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			cn := pullsWiki(t, true, map[string]string{
				"wiki-guide.md": "# Guide\n\n@notes/x.md\n@notes/f/r.md\n", "notes/a.md": "# A\n",
				"spaces/ops/p.md": "# P\n\n## Idea\n", "spaces/ops/q.md": "# Q\n\n@../diary.md\n",
				"spaces/ops/f/r.md": "# R\n\n@../../diary.md\n",
			})
			text := "An idea.\n"
			note, err := cn.CreateQuicknote(dana, "idea", &text, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := cn.WriteDraft(access.AsUser("owner"), draftSaveRead(cn, "notes/a"), "# A\n\nThe owner's draft.\n", false); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(cn.SafePath("spaces/ops/q"), []byte("# Q\n\n@../diary.md\n\nNot in git yet.\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(cn.SafePath("spaces/ops/f/r"), []byte("# R\n\n@../../diary.md\n\nNot in git yet.\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(cn.SafePath("wiki-guide"), []byte("# Guide\n\n@notes/x.md\n@notes/f/r.md\n\nNot in git yet.\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			head := headSHA(t, cn)
			if err := write(cn, note); err == nil {
				t.Fatal("not refused")
			}
			if now := headSHA(t, cn); now != head {
				t.Errorf("committed: %s", cn.RunGit("log", "--format=%s", head+".."+now).Stdout)
			}
		})
	}
}
