package history

import (
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// LastCommitOf reads the assistant from the version's trailers, keeps one
// copy of each name, and takes the time and id as the version has them.
func TestLastCommitOfReadsTheAssistantFromTheTrailers(t *testing.T) {
	at := time.Unix(1700000000, 0)
	names := map[string]string{}
	c := storage.Change{ID: "abc", Author: "Ann", Email: "ann@x", At: at,
		Message: "Edit x\n\n" + ViaTrailerKey + ": Claude\n"}
	got := LastCommitOf(c, names)
	if want := (LastCommit{Author: "Ann", Email: "ann@x", Assistant: CommitMarkOfMessage(c.Message).Assistant, At: at.Unix(), Sha: "abc"}); got != want {
		t.Fatalf("LastCommitOf = %+v, want %+v", got, want)
	}
	if got.Assistant == "" {
		t.Fatalf("no assistant read from %q", c.Message)
	}
	if plain := LastCommitOf(storage.Change{ID: "d", Author: "Ann", Message: "Edit x\n"}, names); plain.Assistant != "" {
		t.Errorf("assistant %q for a version without the trailer", plain.Assistant)
	}
	for _, n := range []string{"Ann", "ann@x", got.Assistant} {
		if _, ok := names[n]; !ok {
			t.Errorf("names = %v, without %q", names, n)
		}
	}
}
