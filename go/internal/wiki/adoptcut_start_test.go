package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/store"
)

// TestStartLogsCutAdopt: a start beside an adopt cut off in its switch
// (design-8 S3) serves, logs "an adopt of <key> was cut off: run it
// again" once, and leaves adopt's journal and stage as they are; beside
// one cut off in its stage, or none, it says nothing of an adopt.
func TestStartLogsCutAdopt(t *testing.T) {
	for _, c := range []struct{ step, want string }{
		{"switch", "Zonewiki: an adopt of dev was cut off: run it again"},
		{"stage", ""},
		{"", ""},
	} {
		t.Run("journal "+c.step, func(t *testing.T) {
			wk := testWiki(t, map[string]string{"main/index": "# Home\n"})
			data := wk.Store.Cfg.Data
			journal := filepath.Join(store.StateDirIn(data), store.AdoptJournalName)
			stage := filepath.Join(store.StateDirIn(data), "adopt", "1", "repo", ".git")
			if c.step != "" {
				putFile(t, wk, ".zone/adopt.json", []byte(`{"key":"dev","step":"`+c.step+`"}`+"\n"))
				if err := os.MkdirAll(stage, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			said := stderrOf(t, func() { wk.MakeReady(store.ReposFormat, store.NotNamed) })
			if got := strings.Count(said, "an adopt of"); c.want == "" && got > 0 || c.want != "" && (got != 1 || !strings.Contains(said, c.want)) {
				t.Errorf("the start said %q, want %q once", said, c.want)
			}
			if c.step == "" {
				return
			}
			if _, err := os.Stat(journal); err != nil {
				t.Errorf("the journal: %v", err)
			}
			if _, err := os.Stat(stage); err != nil {
				t.Errorf("the stage: %v", err)
			}
		})
	}
}
