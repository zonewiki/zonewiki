package pages

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// The files of an undo's plan (UndoPlan.Files), and that they are still so
// as it is made (UploadsAsLeft).

// undoFilesUpload: the rel of the main space's upload name.
func undoFilesUpload(name string) string { return layouttest.Uploads(layouttest.Main, name) }

// undoFilesLand: texts landed in one change (nil: taken away), its version.
func undoFilesLand(t *testing.T, pg *Pages, texts map[string]*string) string {
	t.Helper()
	l := store.Landing{User: "alice", Message: "Change"}
	for rel, text := range texts {
		l.Writes = append(l.Writes, storage.Write{Rel: rel, Text: text})
	}
	if _, err := pg.LandWrites(context.Background(), l); err != nil {
		t.Fatal(err)
	}
	return historyByRelHead(t, pg, "main")
}

// undoFilesAsk: a wiki whose last two changes edited and made a page and an
// upload each, and edited n pages more (n00.md …), then edited that page
// again and took another and an upload away; the undo asked of both.
func undoFilesAsk(t *testing.T, n int) (*Pages, *UndoAsk) {
	t.Helper()
	pg, _, _ := historyByRelPages(t)
	accesstest.Groups(t, pg.Access, nil, "alice:dev,main")
	first, second, third := map[string]*string{}, map[string]*string{}, map[string]*string{}
	put := func(texts map[string]*string, when string, rels ...string) {
		for _, rel := range rels {
			text := when + " " + rel + "\n" // each its own
			texts[rel] = &text
		}
	}
	gone, goneUpload := "main/gone.md", undoFilesUpload("gone.bin")
	put(first, "was", "main/edited.md", gone, undoFilesUpload("edited.bin"), goneUpload)
	put(second, "now", "main/edited.md", "main/made.md", undoFilesUpload("edited.bin"), undoFilesUpload("made.bin"))
	put(third, "later", "main/edited.md")
	third[gone], third[goneUpload] = nil, nil
	for i := range n {
		put(first, "was", fmt.Sprintf("main/n%02d.md", i))
		put(second, "now", fmt.Sprintf("main/n%02d.md", i))
	}
	undoFilesLand(t, pg, first)
	older, newer := undoFilesLand(t, pg, second), undoFilesLand(t, pg, third)
	a, err := pg.UndoAsked(access.AsUser("alice"), []storage.VersionAt{{Store: "main", ID: storage.Version(newer)}, {Store: "main", ID: storage.Version(older)}})
	if err != nil || len(a.Files) != 6+n || len(a.Uploads) != 3 {
		t.Fatalf("the undo asked: %+v, %v; want %d files, 3 of them uploads", a, err, 6+n)
	}
	return pg, a
}

// undoFilesGit: a git first on PATH that runs the shell's words in place of
// a run of command (GIT in them the real git), till the test's end.
func undoFilesGit(t *testing.T, command, words string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" %s \"*) %s ;; esac\nexec %q \"$@\"\n", command, strings.ReplaceAll(words, "GIT", real), real)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// undoFilesRefused: err refuses with a conflict in msg's words on args.
func undoFilesRefused(err error, msg message, args ...any) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == refusal.RefusedConflict && r.Text() == msg.With(args...).String()
}

// undoFilesFewAndMany: the pages more of an undo that asks the history file
// by file, and of one that asks of all at once.
var undoFilesFewAndMany = map[string]int{"few": 1, "many": UndoBatch}

// Each file is planned as it was before the changes, in its own text, few or
// many of them; the plan's uploads are as the changes left them until one is
// changed again, committed or not.
func TestAnUndosFilesArePlannedAsTheyWere(t *testing.T) {
	for name, n := range undoFilesFewAndMany {
		t.Run(name, func(t *testing.T) {
			pg, a := undoFilesAsk(t, n)
			p := &UndoPlan{Commits: a.Commits, Done: &history.Undone{}}
			if err := p.Files(pg, a, "main"); err != nil {
				t.Fatal(err)
			}
			got := map[string]string{}
			for _, s := range p.Steps {
				var body strings.Builder
				switch {
				case s.Text != nil:
					body.WriteString(*s.Text)
				case s.Body != nil:
					if err := s.Body(&body); err != nil || s.Size != int64(body.Len()) {
						t.Errorf("%s: %v, %d bytes of %d", s.Slug, err, body.Len(), s.Size)
					}
				default:
					body.WriteString("(taken away)")
				}
				got[s.Slug] = body.String()
			}
			want := map[string]string{"main/made": "(taken away)", undoFilesUpload("made.bin"): "(taken away)"}
			for _, rel := range a.Files {
				if slug := strings.TrimSuffix(rel, ".md"); want[slug] == "" {
					want[slug] = "was " + rel + "\n"
				}
			}
			if len(p.Steps) != len(want) {
				t.Errorf("%d steps, want %d", len(p.Steps), len(want))
			}
			for slug, text := range want {
				if got[slug] != text {
					t.Errorf("%s: %q planned, want %q", slug, got[slug], text)
				}
			}
			if !slices.Equal(p.Done.Gone, []string{"main/made"}) || !slices.Equal(p.Done.FilesGone, []string{undoFilesUpload("made.bin")}) || len(p.Done.Back) != 2+n || len(p.Done.FilesBack) != 2 {
				t.Errorf("said to be done: %+v", p.Done)
			}
			if err := pg.UploadsAsLeft(p); err != nil {
				t.Errorf("the uploads as the change left them: %v", err)
			}
			edited, again := undoFilesUpload("edited.bin"), "again\n"
			if err := os.WriteFile(filepath.Join(pg.Cfg.Data, edited), []byte(again), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := pg.UploadsAsLeft(p); !undoFilesRefused(err, MsgUndoChangedSince, edited) {
				t.Errorf("an upload changed on disk: %v, want refused", err)
			}
			again = "and landed\n"
			undoFilesLand(t, pg, map[string]*string{edited: &again})
			if err := pg.UploadsAsLeft(p); !undoFilesRefused(err, MsgUndoChangedSince, edited) {
				t.Errorf("an upload changed again: %v, want refused", err)
			}
		})
	}
}

// What the history or git fails to say refuses the undo: a text not read
// names its page, the last one where git fails once all are handed out; no
// status is no "nothing uncommitted", for the plan and the uploads' check.
func TestAnUndoOfWhatCantBeReadIsRefused(t *testing.T) {
	for _, c := range []struct{ name, words, slug string }{
		{"at the first", "exit 1", "main/edited"},
		{"after the last", `GIT "$@"; exit 1`, fmt.Sprintf("main/n%02d", UndoBatch-1)},
	} {
		t.Run("the texts, failing "+c.name, func(t *testing.T) {
			pg, a := undoFilesAsk(t, UndoBatch)
			undoFilesGit(t, "cat-file --batch", c.words)
			p := &UndoPlan{Commits: a.Commits, Done: &history.Undone{}}
			if err := p.Files(pg, a, "main"); !undoFilesRefused(err, msgUndoTextUnreadable, c.slug) {
				t.Errorf("%v, want refused by %s", err, c.slug)
			}
		})
	}
	for name, n := range undoFilesFewAndMany {
		t.Run("the status, of "+name, func(t *testing.T) {
			pg, a := undoFilesAsk(t, n)
			planned := &UndoPlan{Commits: a.Commits, Done: &history.Undone{}}
			if err := planned.Files(pg, a, "main"); err != nil {
				t.Fatal(err)
			}
			undoFilesGit(t, "status", "exit 1")
			p := &UndoPlan{Commits: a.Commits, Done: &history.Undone{}}
			if err := p.Files(pg, a, "main"); err == nil || !strings.Contains(err.Error(), "not in git yet couldn't be read") || len(p.Steps) != 0 {
				t.Errorf("the plan: %v, %d steps; want refused", err, len(p.Steps))
			}
			if err := pg.UploadsAsLeft(planned); err == nil || !strings.Contains(err.Error(), "not in git yet couldn't be read") {
				t.Errorf("the uploads' check: %v, want refused", err)
			}
		})
	}
}

// A file that isn't as the undo first saw it, that couldn't be looked at,
// or that is there though the change took it away and git doesn't name it
// (.gitignore hides it), is refused and nothing of it planned.
func TestAnUndosFileNotAsSeenIsRefused(t *testing.T) {
	pg, a := undoFilesAsk(t, 0)
	if err := os.WriteFile(filepath.Join(pg.Cfg.Data, "main", ".git", "info", "exclude"), []byte("gone.*\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	goneUpload, edited := undoFilesUpload("gone.bin"), undoFilesUpload("edited.bin")
	for _, rel := range []string{"main/gone.md", goneUpload} {
		if err := os.WriteFile(filepath.Join(pg.Cfg.Data, rel), []byte("by hand\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		if held, err := pg.IsUncommitted(filepath.Join(pg.Cfg.Data, rel)); held || err != nil {
			t.Fatalf("%s uncommitted: %v %v; want it hidden from git", rel, held, err)
		}
	}
	unseen := errors.New("can't be looked at")
	for _, c := range []struct {
		name, rel string
		look      undoLook
		refused   func(error) bool
	}{
		{"a page there though taken away", "main/gone.md", pg.undoLookAt(a, "main/gone.md"),
			func(err error) bool { return undoFilesRefused(err, msgUndoIgnored, "main/gone") }},
		{"an upload there though taken away", goneUpload, pg.undoLookAt(a, goneUpload),
			func(err error) bool { return undoFilesRefused(err, msgUndoIgnored, goneUpload) }},
		{"a page made since the look", "main/edited.md", undoLook{},
			func(err error) bool { return undoFilesRefused(err, MsgUndoChangedSince, "main/edited") }},
		{"a page not looked at", "main/edited.md", undoLook{err: unseen},
			func(err error) bool { return errors.Is(err, unseen) }},
		{"an upload not looked at", edited, undoLook{err: unseen},
			func(err error) bool { return errors.Is(err, unseen) }},
	} {
		p := &UndoPlan{Commits: a.Commits, Done: &history.Undone{}}
		if err := p.file(pg, a, "main", c.rel, c.look, nil, nil); !c.refused(err) || len(p.Steps) != 0 {
			t.Errorf("%s: %v, %d steps; want refused", c.name, err, len(p.Steps))
		}
	}
	// The look itself: a link in an upload's place is no upload that isn't
	// there.
	if err := os.Remove(filepath.Join(pg.Cfg.Data, edited)); err != nil {
		t.Fatal(err)
	}
	if look := pg.undoLookAt(&UndoAsk{Uploads: map[string]place.Place{edited: a.Uploads[edited]}}, edited); look.there() || look.err != nil {
		t.Errorf("an upload that isn't there: %+v", look)
	}
	if err := os.Symlink("made.bin", filepath.Join(pg.Cfg.Data, edited)); err != nil {
		t.Fatal(err)
	}
	if look := pg.undoLookAt(a, edited); !undoFilesRefused(look.err, msgUndoFileUnwritable, edited) {
		t.Errorf("a link in an upload's place: %+v, want refused", look)
	}
}
