package spaces

import (
	"os"
	"strings"
	"testing"
	"time"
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
		log := spacesStderrOf(t, func() {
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
	}
}
