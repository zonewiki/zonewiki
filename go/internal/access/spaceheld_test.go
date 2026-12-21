package access

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// renameFilesHeld: write run under the settings lock, as the rename's
// step 3c runs it, failing the test where it doesn't end within seconds
// (a space file's own lock taken under it waits for good).
func renameFilesHeld(t *testing.T, ac *Access, write func(h *store.SettingsLock) error) error {
	t.Helper()
	h, err := ac.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	done := make(chan error, 1)
	go func() { done <- write(h) }()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the held write of the spaces' files waits under the settings lock")
		return nil
	}
}

// renameFilesLog: the lines of .zone/spaces.log, read.
func renameFilesLog(t *testing.T, ac *Access) []people.SpaceLogLine {
	t.Helper()
	b, err := os.ReadFile(ac.StatePath(people.SpacesLogName))
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		t.Fatal(err)
	}
	var out []people.SpaceLogLine
	for l := range strings.Lines(string(b)) {
		if strings.Contains(l, "~") {
			t.Errorf("a line of spaces.log names a private space: %s", l)
		}
		var line people.SpaceLogLine
		if err := json.Unmarshal([]byte(l), &line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	return out
}

func renameFilesText(t *testing.T, ac *Access, file string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(ac.StatePath(people.SpaceFilesDir, file))
	if os.IsNotExist(err) {
		return "", false
	} else if err != nil {
		t.Fatal(err)
	}
	return string(b), true
}

// Share…'s files: the made file written with its one line, the private
// file gone with none; a second run writes nothing; a made file saying
// something else refuses and keeps the private file.
func TestShareHeldSpaceFilesWriteTheMadeFileAlone(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = My journal\n")
	entries := []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "bob", Role: people.SpaceWrites}}
	base := len(renameFilesLog(t, ac))
	share := func(h *store.SettingsLock) error {
		return ac.ShareHeldSpaceFiles(h, "alice", "journal", "Journal", entries)
	}
	for run := range 2 {
		if err := renameFilesHeld(t, ac, share); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if _, there := renameFilesText(t, ac, "~alice/journal"); there {
			t.Fatalf("run %d: the private file is still there", run)
		}
		text, _ := renameFilesText(t, ac, "journal")
		if !strings.Contains(text, "alice:owns, bob") || !strings.Contains(text, "Journal") {
			t.Fatalf("run %d: the made file says %q", run, text)
		}
		log := renameFilesLog(t, ac)[base:]
		if len(log) != 1 || log[0].Space != "journal" || log[0].By != "alice" || log[0].Title == nil || *log[0].Title != "Journal" || len(log[0].Added) != 2 {
			t.Fatalf("run %d: spaces.log is %+v, want the made file's one line", run, log)
		}
	}

	writeSpace(t, ac, "~alice/notes", "title = Notes\n")
	writeSpace(t, ac, "notes", "members = carol:owns\n")
	err := renameFilesHeld(t, ac, func(h *store.SettingsLock) error {
		return ac.ShareHeldSpaceFiles(h, "alice", "notes", "", entries)
	})
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedExists {
		t.Fatalf("a made file saying something else: %v, want refused as taken", err)
	}
	if _, there := renameFilesText(t, ac, "~alice/notes"); !there {
		t.Fatal("a refused share removed the private file")
	}
	if text, _ := renameFilesText(t, ac, "notes"); text != "members = carol:owns\n" {
		t.Fatalf("a refused share changed the made file: %q", text)
	}
	if log := renameFilesLog(t, ac)[base:]; len(log) != 1 {
		t.Fatalf("a refused share logged: %+v", log)
	}
}

// A made file that can't be read as a space's refuses Share… as taken
// (fail-closed: never written over), the private file kept, nothing
// logged.
func TestShareHeldSpaceFilesRefuseABrokenMadeFile(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/notes", "title = Notes\n")
	writeSpace(t, ac, "notes", "[unclosed\n")
	base := len(renameFilesLog(t, ac))
	err := renameFilesHeld(t, ac, func(h *store.SettingsLock) error {
		return ac.ShareHeldSpaceFiles(h, "alice", "notes", "", []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}})
	})
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedExists {
		t.Fatalf("a broken made file: %v, want refused as taken", err)
	}
	if _, there := renameFilesText(t, ac, "~alice/notes"); !there {
		t.Fatal("a refused share removed the private file")
	}
	if text, _ := renameFilesText(t, ac, "notes"); text != "[unclosed\n" {
		t.Fatalf("a refused share changed the broken made file: %q", text)
	}
	if log := renameFilesLog(t, ac)[base:]; len(log) != 0 {
		t.Fatalf("a refused share logged: %+v", log)
	}
}

// Make private's files: the private file written with no line, the made
// file kept, ended = private, with its one line; a second run writes
// nothing; a private file there is kept as it is.
func TestMakePrivateHeldSpaceFilesEndTheMadeFile(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "journal", "title = Journal\nmembers = alice:owns, bob\n")
	base := len(renameFilesLog(t, ac))
	for run := range 2 {
		if err := renameFilesHeld(t, ac, func(h *store.SettingsLock) error {
			return ac.MakePrivateHeldSpaceFiles(h, "alice", "journal", "Journal", "")
		}); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if text, _ := renameFilesText(t, ac, "~alice/journal"); text != "title = Journal\n" {
			t.Fatalf("run %d: the private file says %q", run, text)
		}
		text, _ := renameFilesText(t, ac, "journal")
		if !strings.Contains(text, "ended = private") || !strings.Contains(text, "alice:owns, bob") {
			t.Fatalf("run %d: the made file says %q", run, text)
		}
		log := renameFilesLog(t, ac)[base:]
		if len(log) != 1 || log[0].Space != "journal" || log[0].By != "alice" || !log[0].Ended || log[0].Title != nil || len(log[0].Added)+len(log[0].Removed) != 0 {
			t.Fatalf("run %d: spaces.log is %+v, want the made file's one line", run, log)
		}
	}

	writeSpace(t, ac, "ops2", "members = alice:owns\n")
	writeSpace(t, ac, "~alice/ops2", "title = Kept\n")
	if err := renameFilesHeld(t, ac, func(h *store.SettingsLock) error {
		return ac.MakePrivateHeldSpaceFiles(h, "alice", "ops2", "", "")
	}); err != nil {
		t.Fatal(err)
	}
	if text, _ := renameFilesText(t, ac, "~alice/ops2"); text != "title = Kept\n" {
		t.Fatalf("a private file there was rewritten: %q", text)
	}
}

// Make private writes the repository's first commit beside ended =
// private (none where it has no repository, one there taken away); and
// Share…'s files write an ended file whose sole owner is the sharer anew
// (the take-back), restored with its line, but refuse one that names
// anyone else too, left as it is.
func TestHeldSpaceFilesTakeBack(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "shed", "title = Shed\nmembers = alice:owns\nrepo = stale\n")
	for _, repo := range []string{"", "abc123"} {
		if err := renameFilesHeld(t, ac, func(h *store.SettingsLock) error {
			return ac.MakePrivateHeldSpaceFiles(h, "alice", "shed", "Shed", repo)
		}); err != nil {
			t.Fatal(err)
		}
		text, _ := renameFilesText(t, ac, "shed")
		if sp := people.ParseSpace("shed", text); !sp.EndedPrivate || sp.Repo != repo {
			t.Fatalf("repo %q: the made file says %q", repo, text)
		}
	}
	text, _ := renameFilesText(t, ac, "shed")
	writeSpace(t, ac, "shed", "# mine\n"+text)
	base := len(renameFilesLog(t, ac))
	if err := renameFilesHeld(t, ac, func(h *store.SettingsLock) error {
		return ac.ShareHeldSpaceFiles(h, "alice", "shed", "Shed", []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "bob", Role: people.SpaceReads}})
	}); err != nil {
		t.Fatalf("the take-back: %v", err)
	}
	if text, _ := renameFilesText(t, ac, "shed"); text != "members = alice:owns, bob:reads\ntitle = Shed\n" {
		t.Errorf("the made file after the take-back: %q", text)
	}
	if log := renameFilesLog(t, ac)[base:]; len(log) != 1 || !log[0].Restored || log[0].Title != nil || len(log[0].Added) != 1 || log[0].Added[0] != "bob:reads" {
		t.Errorf("the take-back's line: %+v", log)
	}

	ended := "members = alice:owns, bob:owns\nended = private\nrepo = abc123\n"
	writeSpace(t, ac, "barn", ended)
	err := renameFilesHeld(t, ac, func(h *store.SettingsLock) error {
		return ac.ShareHeldSpaceFiles(h, "alice", "barn", "", nil)
	})
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedExists {
		t.Errorf("an ended file with a co-owner: %v", err)
	}
	if text, _ := renameFilesText(t, ac, "barn"); text != ended {
		t.Errorf("the refused ended file was changed: %q", text)
	}
}
