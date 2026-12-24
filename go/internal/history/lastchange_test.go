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

// WrittenBy names the author (with their assistant) and then the
// co-writers, the author once also where With names them, Zonewiki's own
// ("") left out; CoWriters is what follows the author.
func TestWrittenByNamesTheCoWriters(t *testing.T) {
	for _, c := range []struct {
		by, author string
		with       []string
		want       string
	}{
		{"alice", "alice", nil, "alice"},
		{"alice", "alice", []string{"bob"}, "alice and bob"},
		{"alice", "alice", []string{"bob", "carol"}, "alice, bob and carol"},
		{"alice", "alice", []string{"alice", "bob"}, "alice and bob"},
		{"alice through Claude", "alice", []string{"bob"}, "alice through Claude and bob"},
		{"alice through Claude", "alice", []string{"alice", "bob", "carol"}, "alice through Claude, bob and carol"},
		{"alice's assistant", "alice", []string{"alice"}, "alice's assistant"},
		{"", "", []string{"bob"}, "bob"},
		{"", "", []string{"bob", "carol"}, "bob and carol"},
		{"", "", nil, ""},
	} {
		if got := WrittenBy(c.by, c.author, c.with); got != c.want {
			t.Errorf("WrittenBy(%q, %q, %q) = %q, want %q", c.by, c.author, c.with, got, c.want)
		}
		if got := c.by + CoWriters(c.by, c.author, c.with); got != c.want {
			t.Errorf("CoWriters(%q, %q, %q) after by = %q, want %q", c.by, c.author, c.with, got, c.want)
		}
	}
	e := GitEntry{Author: "alice", CommitMark: CommitMark{Assistant: TokenVia, With: []string{"bob"}}}
	if got := e.Writers(); got != "alice through an assistant and bob" {
		t.Errorf("Writers = %q", got)
	}
	if !(CommitMark{With: []string{"bob"}}).OthersWith("alice") || (CommitMark{With: []string{"alice"}}).OthersWith("alice") || (CommitMark{}).OthersWith("alice") {
		t.Error("OthersWith: only a co-writer other than the name counts")
	}
}

// By takes a version its user wrote or co-wrote; asked with an
// assistant or a connection, the author's alone: the assistant acted for
// them, not for a co-writer.
func TestChangesOfByTakesTheCoWriters(t *testing.T) {
	coWritten := CommitMark{With: []string{"bob"}}
	throughClaude := CommitMark{Assistant: "Claude", With: []string{"bob"}}
	for _, c := range []struct {
		of     ChangesOf
		author string
		m      CommitMark
		want   bool
	}{
		{ChangesOf{By: "bob"}, "alice", coWritten, true},
		{ChangesOf{By: "alice"}, "alice", coWritten, true},
		{ChangesOf{By: "carol"}, "alice", coWritten, false},
		{ChangesOf{By: "bob"}, "alice", CommitMark{}, false},
		{ChangesOf{By: "bob"}, "alice", throughClaude, true},
		{ChangesOf{By: "bob", Assistant: true}, "alice", throughClaude, false},
		{ChangesOf{By: "bob", Via: "Claude"}, "alice", throughClaude, false},
		{ChangesOf{By: "alice", Via: "Claude"}, "alice", throughClaude, true},
	} {
		if got := c.of.Takes(c.author, c.m); got != c.want {
			t.Errorf("%+v takes %s's %+v: %v, want %v", c.of, c.author, c.m, got, c.want)
		}
	}
}

// A row of the last-change table is the last commit it was made of,
// every field back as it was.
func TestLastChangeRowIsItsCommit(t *testing.T) {
	row := LastChange{Author: "Ann", Email: "ann@x", Assistant: "token:1", With: []string{"bob"}, At: 1700000000, Sha: "abc"}
	want := LastCommit{Author: "Ann", Email: "ann@x", Assistant: "token:1", With: []string{"bob"}, At: 1700000000, Sha: "abc"}
	if got := row.Commit(); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}
