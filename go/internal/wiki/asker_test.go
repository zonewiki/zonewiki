package wiki_test

import (
	"encoding/json"
	"testing"
	"zonewiki/internal/access"
)

// An asker put where a name is written reads as the name.
func TestAnAskerIsWrittenAsItsName(t *testing.T) {
	t.Parallel()
	a := access.Asker{Name: "alice", ReadOnly: true}
	if b, _ := json.Marshal(map[string]any{"me": a}); string(b) != `{"me":"alice"}` {
		t.Errorf("in JSON: %s", b)
	}
	if s := "by " + a.String(); s != "by alice" {
		t.Error(s)
	}
}
