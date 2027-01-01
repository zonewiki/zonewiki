package spaces

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
)

// A change of the settings that another request's look takes up, before its
// own does, is logged with who made it; not where someone wrote over it by
// hand first.
func TestAChangeAnotherLookTookNamesItsAuthor(t *testing.T) { // not beside others: it reads what goes to stderr
	for name, c := range map[string]struct {
		byHand string // written over the change
		line   string
	}{
		"her change alone": {"", "Change settings: locale (by dana)\n"},
		"written over":     {"timezone = Europe/Vienna\n", "Change settings: locale, timezone\n"},
	} {
		wk, path := heldWiki(t)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		log := plaintest.StderrOf(t, func() {
			wk.ReloadMu.Lock() // another's look, which she waits for
			done := make(chan error, 1)
			go func() {
				done <- wk.ChangeSettings("dana", func(f *settingsfile.File) error { f.Set("", "locale", "de"); return nil })
			}()
			text := string(before)
			for end := time.Now().Add(20 * time.Second); text == string(before) && time.Now().Before(end); time.Sleep(time.Millisecond) {
				b, err := os.ReadFile(path)
				if err != nil {
					t.Error(err)
				}
				text = string(b)
			}
			if c.byHand != "" {
				if err := settingsfile.Write(path, c.byHand+text); err != nil {
					t.Error(err)
				}
			}
			wk.LastLook = time.Time{}
			rest, err := wk.lookAtSettings()
			wk.ReloadMu.Unlock()
			rest()
			if own := <-done; err != nil || own != nil {
				t.Errorf("%s: the look %v, her change %v", name, err, own)
			}
		})
		if !strings.Contains(log, c.line) || strings.Count(log, "Change settings:") != 1 {
			t.Errorf("%s: the log %q, want the line %q", name, log, c.line)
		}
		wrote, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		changeAuthorByHand(t, wk, path, string(before))
		if log := changeAuthorByHand(t, wk, path, strings.TrimPrefix(string(wrote), c.byHand)); strings.Contains(log, "(by") {
			t.Errorf("%s: the same change by hand later: %q", name, log)
		}
	}
}

// changeAuthorByHand: the log of the look that takes text, written into the
// settings file by hand, up.
func changeAuthorByHand(t *testing.T, wk *spacesTestWiki, path, text string) string {
	t.Helper()
	if err := settingsfile.Write(path, text); err != nil {
		t.Fatal(err)
	}
	wk.LastLook = time.Time{}
	log := plaintest.StderrOf(t, wk.ReloadSettings)
	if !strings.Contains(log, "Change settings:") {
		t.Fatalf("the change by hand isn't taken up: %q", log)
	}
	return log
}

// A change that couldn't be written is no one's: made by hand after it, it
// isn't logged as theirs.
func TestAChangeNotWrittenNamesNoOneLater(t *testing.T) { // not beside others: it reads what goes to stderr
	wk, path := heldWiki(t)
	if err := wk.ChangeSettings("dana", func(f *settingsfile.File) error { f.Set("", "locale", "en"); return nil }); err != nil {
		t.Fatal(err) // the file as Zonewiki writes it
	}
	text, dir := "", filepath.Dir(path)
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	err := wk.ChangeSettings("dana", func(f *settingsfile.File) error {
		f.Set("", "locale", "de")
		text = f.Text()
		return os.Chmod(dir, 0o500)
	})
	if err == nil {
		t.Fatal("written: the test sees nothing")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if log := changeAuthorByHand(t, wk, path, text); strings.Contains(log, "(by") {
		t.Errorf("logged as a failed change's author's (%v): %q", err, log)
	}
}

// The same change sent twice: the second, refused as the first is written
// already, leaves the first its author.
func TestARefusedTwinLeavesTheAuthor(t *testing.T) { // not beside others: it reads what goes to stderr
	wk, path := heldWiki(t)
	german := func(f *settingsfile.File) error { f.Set("", "locale", "de"); return nil }
	log := plaintest.StderrOf(t, func() {
		err := wk.ChangeSettings("dana", func(f *settingsfile.File) error {
			first, err := people.ReadConfigFile(path)
			if err != nil {
				return err
			}
			if err := german(first); err != nil {
				return err
			}
			if _, err := wk.saveConfig(first, "dana", nil, NotSaid); err != nil {
				t.Errorf("the first change: %v", err)
			}
			return german(f)
		})
		if err == nil {
			t.Error("the second change is made, on a file that moved")
		}
		wk.LastLook = time.Time{}
		wk.ReloadSettings()
	})
	if !strings.Contains(log, "Change settings: locale (by dana)\n") {
		t.Errorf("the first change's line: %q", log)
	}
}
