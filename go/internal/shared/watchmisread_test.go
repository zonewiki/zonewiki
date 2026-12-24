package shared

import (
	"encoding/json"
	"testing"
)

// A watch file whose keys hold something else than they should is an
// error, never read as one that watches less.
func TestWatchedOfAnotherShapeIsAnError(t *testing.T) {
	for _, text := range []string{`{"watch": 3}`, `{"watch": {"main/a": 1}, "editor": []}`, `[]`} {
		var w Watched
		if err := json.Unmarshal([]byte(text), &w); err == nil {
			t.Errorf("%s: read as %+v", text, w)
		}
	}
}
