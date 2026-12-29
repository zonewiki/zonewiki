// What the tests of the sequences, the start and the histories share.

package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
)

// finishMoveTrailers: the Zone-Move trailers of r's commits, newest
// first.
func finishMoveTrailers(r *repo) []string {
	return regexp.MustCompile(`Zone-Move: [0-9a-f]+`).FindAllString(r.RunGit("log", "--format=%B").Stdout, -1)
}

// finishStart: what a start does with .zone/sequences (DropSequences), the
// steps no longer stopped.
func finishStart(t *testing.T, st *Store) {
	t.Helper()
	st.Steps = nil
	if err := st.DropSequences(); err != nil {
		t.Fatal(err)
	}
}

// sequenceStopAt: a Steps that stops at step, as a process killed there.
func sequenceStopAt(step Step) func(Step, Landing) error {
	return func(at Step, _ Landing) error {
		if at == step {
			return errors.New("killed")
		}
		return nil
	}
}

// finishStderr: what f writes on standard error, Zonewiki's log among
// it. It swaps os.Stderr, the process's: never from a test that runs in
// parallel.
func finishStderr(t *testing.T, f func()) string {
	t.Helper()
	plaintest.Alone(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	defer func() { os.Stderr = was }() // also where f stops the test
	f()
	w.Close()
	return <-done
}

// finishFirstPut: text in r's folder at the wiki's rel, by hand.
func finishFirstPut(t *testing.T, r *repo, rel, text string) {
	t.Helper()
	path := filepath.Join(r.dir(), filepath.FromSlash(strings.TrimPrefix(rel, string(r.key)+"/")))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// finishRestRemove: r's file name taken away by hand.
func finishRestRemove(t *testing.T, r *repo, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(r.dir(), name)); err != nil {
		t.Fatal(err)
	}
}

// sequenceWaitsMove: main/<from>.md moved to dev/<to>.md, as
// sequenceIntentMove, its pairing in its Sequence.
func sequenceWaitsMove(t *testing.T, st *Store, from, to string) (Landing, Sequence) {
	l := Landing{User: "alice", Writes: []storage.Write{{Rel: "main/" + from + ".md"}, routedText("dev/"+to+".md", "# main\n")},
		Expect: []storage.Expect{{Rel: "main/" + from + ".md", At: sequenceIntentStamp(t, st, "main/"+from+".md")}, {Rel: "dev/" + to + ".md"}}}
	seq := sequenceSays(SequenceMove)
	seq.Pairs = [][2]string{{"main/" + from + ".md", "dev/" + to + ".md"}}
	return l, seq
}

// sequenceWaitsRefused: a move of main/index.md into dev/again.md is
// refused as want says, nothing written in either store, the intents
// as they were.
func sequenceWaitsRefused(t *testing.T, st *Store, main, dev *repo, want error) {
	t.Helper()
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	intents, _ := os.ReadDir(st.StatePath(sequencesFolder)) // none where it can't be listed
	l, seq := sequenceWaitsMove(t, st, "index", "again")
	if _, err := st.LandSequence(t.Context(), l, seq); !errors.Is(err, want) {
		t.Errorf("a move out of main answers %v, want %v", err, want)
	}
	if routedRepoState(t, main) != befores[0] || routedRepoState(t, dev) != befores[1] {
		t.Error("the refused move wrote something")
	}
	if got, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(got) != len(intents) {
		t.Errorf("intents %v, want %v", got, intents)
	}
}
