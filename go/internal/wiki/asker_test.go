package wiki

import (
	"encoding/json"
	"testing"
)

// An asker put where a name is written reads as the name.
func TestAnAskerIsWrittenAsItsName(t *testing.T) {
	a := Asker{Name: "alice", ReadOnly: true}
	if b, _ := json.Marshal(map[string]any{"me": a}); string(b) != `{"me":"alice"}` {
		t.Errorf("in JSON: %s", b)
	}
	if s := "by " + a.String(); s != "by alice" {
		t.Error(s)
	}
}
