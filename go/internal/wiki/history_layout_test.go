package wiki_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// What lies in private/ and groups/ from before spaces/, which with users
// is no one's on disk (docs/spec/users.md): someone else's change leaves it
// alone. What the history holds there is read as any main-space path.

// HistoryPlaceOf differs from PlaceOf only in how it reads spaces/, so the
// doors that read the past ask the rule of the doors to what is on disk
// everywhere else; without users it is everyone's, as PlaceOf.
func TestTheHistorysPlaceIsTheLiveOne(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	for _, rel := range []string{"index", "notes/x.md", "spaces/~/alice/x", "spaces/~/bob/x", "spaces/dev/x", "spaces/x_y/z", "spaces/~/ghost/x",
		"spaces", "Spaces/~/Alice/x", "_tasks/tasks.json", "_tasks/files/abc/_assets/a.png", ".zone/config", "privately/alice/x", "groupsx/dev/x"} {
		if wk.HistoryPlaceOf(rel) != wk.PlaceOf(rel) {
			t.Errorf("%s: the history's place isn't PlaceOf's", rel)
		}
		for _, name := range []string{"alice", "bob", store.Visitor} {
			if wk.CanSeeInHistory(access.AsUser(name), rel) != wk.CanSeePath(access.AsUser(name), rel) {
				t.Errorf("%s, %s: the history's rule isn't CanSeePath's", name, rel)
			}
		}
	}
	plain := wikitest.New(t, nil)
	for _, rel := range []string{"private/alice/x", "groups/dev/x", "private"} {
		if !plain.HistoryPlaceOf(rel).Shared() || !plain.CanSeeInHistory(access.Asker{}, rel+".md") {
			t.Errorf("without users %s isn't everyone's", rel)
		}
	}
}

// A version under private/<user>/ or groups/<group>/, where a user's and a
// space's pages were kept before spaces/, is no longer that user's or that
// space's past: it is read as the same path is on disk (PlaceOf), in any
// case, so alice reads neither her old private pages' past nor dev's.
func TestThePastInTheOldFoldersIsNoUsersNorSpaces(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	for rel, was := range map[string]wiki.Place{
		"private/alice/x.md": {Kind: place.OfUser, Name: "alice"}, "Private/Alice/x.md": {Kind: place.OfUser, Name: "alice"},
		"private/bob/../alice/x.md": {Kind: place.OfUser, Name: "alice"},
		"groups/dev/x.md":           {Kind: place.OfSpace, Name: "dev"}, "Groups/DEV/x.md": {Kind: place.OfSpace, Name: "dev"},
		"groups/dev/_tasks/files/abc/a.png": {Kind: place.OfSpace, Name: "dev"},
	} {
		if got := wk.HistoryPlaceOf(rel); got == was || got != wk.PlaceOf(rel) {
			t.Errorf("HistoryPlaceOf(%q) = %+v, want PlaceOf's %+v, not the old place's", rel, got, wk.PlaceOf(rel))
		}
		for _, name := range []string{"alice", "bob", store.Visitor} {
			if wk.CanSeeInHistory(access.AsUser(name), rel) != wk.CanSeePath(access.AsUser(name), rel) {
				t.Errorf("%s, %s: the history's rule isn't CanSeePath's", name, rel)
			}
		}
	}
}

// What someone else's change rewrites on every page (links re-pointed for
// a rename, a folder's move, a note appended or a group renamed; a tag or
// a list renamed in embeds) leaves what lies in private/ or groups/ alone:
// not written, not committed, so its former place's people don't read it
// in the history, and the commit holds only what its writer sees (bob
// undoes his own tag's rename). Nor is a no one's page elsewhere (a link
// in spaces/~/ghost/, of a removed user) for a rename or a folder's move in
// the main space: links follow a move only where someone reads.
func TestOthersWritesLeaveTheOldFoldersAlone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		do   func(t *testing.T, wk *wiki.Wiki) (sha string)
	}{
		{"a rename", func(t *testing.T, wk *wiki.Wiki) string {
			if _, _, err := wk.RenamePageOp(access.AsUser("bob"), "notes/shared", "notes/shared2", "", ""); err != nil {
				t.Fatal(err)
			}
			return wikitest.HeadSHA(t, wk)
		}},
		{"a folder's move", func(t *testing.T, wk *wiki.Wiki) string {
			if _, _, _, err := wk.MoveFolderOp(access.AsUser("bob"), "notes", "notes2", "", ""); err != nil {
				t.Fatal(err)
			}
			return wikitest.HeadSHA(t, wk)
		}},
		{"a note appended", func(t *testing.T, wk *wiki.Wiki) string {
			note, err := wk.CreateQuicknote(access.AsUser("bob"), "Idea", nil, "")
			if err != nil {
				t.Fatal(err)
			}
			for _, rel := range []string{"Private/Alice/caps.md", "groups/apollo/a.md", "spaces/~/ghost/g.md"} {
				p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
				text := wikitest.FileText(t, p)
				if err := os.WriteFile(p, []byte(text+" [["+note+"]]\n"), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, _, err := wk.AppendQuicknote(access.AsUser("bob"), note, "notes/shared", "Idea", ""); err != nil {
				t.Fatal(err)
			}
			return wikitest.HeadSHA(t, wk)
		}},
		{"a tag renamed", func(t *testing.T, wk *wiki.Wiki) string {
			if _, err := wk.RenameTagOp(access.AsUser("bob"), "foo", "bar", false, ""); err != nil {
				t.Fatal(err)
			}
			sha := wikitest.HeadSHA(t, wk)
			if _, err := wk.UndoChangesOp(access.AsUser("bob"), []string{sha}, "", nil); err != nil {
				t.Errorf("bob can't undo his tag's rename: %v", err)
			}
			return sha
		}},
		{"a list renamed", func(t *testing.T, wk *wiki.Wiki) string {
			if _, err := wk.RenameListOp(access.AsUser("bob"), "team", "crew", ""); err != nil {
				t.Fatal(err)
			}
			return wikitest.HeadSHA(t, wk)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := wikitest.OldLayout(t)
			wikitest.TeamList(t, wk, "bob")
			at := func(rel string) string { return filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)) }
			embeds := " [[notes/shared]] [[tasks: tag=foo]] [[tasks: list=team]]\n"
			left := map[string]string{
				"Private/Alice/caps.md": "# Caps\n\nsecretlivewords" + embeds,
				"groups/apollo/a.md":    "# A\n\napollowords" + embeds,
			}
			for rel, text := range left {
				if err := os.WriteFile(at(rel), []byte(text), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			wikitest.WritePage(t, wk, "spaces/~/ghost/g.md")
			if err := os.WriteFile(at("spaces/~/ghost/g.md"), []byte("# G\n\n[[notes/shared]]\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(at("notes/shared.md"), []byte("# Shared\n\n[[tasks: tag=foo]] [[tasks: list=team]]\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := wk.GitCommit("bob", "Save", at("notes/shared.md"), at("spaces/~/ghost/g.md")); err != nil {
				t.Fatal(err)
			}
			setup := wikitest.HeadSHA(t, wk)
			before := len(wikitest.Must(wk.PageLog(access.AsUser("alice"), at("Private/Alice/caps.md"))))
			ghost := wikitest.FileText(t, at("spaces/~/ghost/g.md"))
			sha := c.do(t, wk)
			for rel, text := range left {
				if got := wikitest.FileText(t, at(rel)); !strings.HasPrefix(got, text) {
					t.Errorf("%s rewritten: %q", rel, got)
				}
			}
			for _, f := range wk.GitUncommittedFiles() {
				delete(left, f.Filepath)
			}
			if len(left) > 0 {
				t.Errorf("committed: %v", left)
			}
			if n := len(wikitest.Must(wk.PageLog(access.AsUser("alice"), at("Private/Alice/caps.md")))); n != before {
				t.Errorf("alice's old page gained %d versions", n-before)
			}
			for _, e := range wikitest.Must(wk.WikiChanges(access.AsUser("alice"), wiki.ChangesOf{}, 5)) {
				if e.Sha == setup {
					break
				}
				for _, f := range e.Files {
					if strings.HasPrefix(strings.ToLower(f), "private/") || strings.HasPrefix(f, "groups/") {
						t.Errorf("alice's Changes: %s in %s", f, e.Msg)
					}
				}
			}
			if out := wk.RunGit("show", "--name-only", "--format=", sha).Stdout; strings.Contains(strings.ToLower(out), "private/") || strings.Contains(out, "groups/") {
				t.Errorf("the commit holds %q", out)
			}
			if (c.name == "a rename" || c.name == "a folder's move") && wikitest.FileText(t, at("spaces/~/ghost/g.md")) != ghost {
				t.Error("a no one's page outside the main space was rewritten")
			}
		})
	}
}
