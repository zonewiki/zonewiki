package history

import (
	"reflect"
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
	if want := (LastCommit{Author: "Ann", Email: "ann@x", Assistant: CommitMarkOfMessage(c.Message).Assistant, At: at.Unix(), Sha: "abc"}); !reflect.DeepEqual(got, want) {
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

// LastCommitOf reads the co-writers from the trailers too, each name kept
// once among the scan's names; none for a version without them.
func TestLastCommitOfReadsTheCoWriters(t *testing.T) {
	names := map[string]string{}
	c := storage.Change{ID: "abc", Author: "alice", Message: "Update p\n\n" + CoWriterTrailerKey + ": bob <" + AuthorEmail("bob") + ">\n"}
	if got := LastCommitOf(c, names); !reflect.DeepEqual(got.With, []string{"bob"}) {
		t.Errorf("With = %q, want bob", got.With)
	}
	if _, ok := names["bob"]; !ok {
		t.Errorf("names = %v, without bob", names)
	}
	if got := LastCommitOf(storage.Change{ID: "d", Author: "alice", Message: "Update p\n"}, names); got.With != nil {
		t.Errorf("With = %q for a version without co-writers", got.With)
	}
}

// WrittenBy names the author and the co-writers in a row, the author
// once, Zonewiki's own ("") left out.
func TestWrittenByNamesTheCoWriters(t *testing.T) {
	for _, c := range []struct {
		author string
		with   []string
		want   string
	}{
		{"alice", nil, "alice"},
		{"alice", []string{"bob"}, "alice and bob"},
		{"alice", []string{"bob", "carol"}, "alice, bob and carol"},
		{"alice", []string{"alice", "bob"}, "alice and bob"},
		{"", []string{"bob"}, "bob"},
		{"", nil, ""},
	} {
		if got := WrittenBy(c.author, c.with); got != c.want {
			t.Errorf("WrittenBy(%q, %q) = %q, want %q", c.author, c.with, got, c.want)
		}
	}
	if !(CommitMark{With: []string{"bob"}}).OthersWith("alice") || (CommitMark{With: []string{"alice"}}).OthersWith("alice") || (CommitMark{}).OthersWith("alice") {
		t.Error("OthersWith: only a co-writer other than the name counts")
	}
}
