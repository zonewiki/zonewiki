// The contract of a Landing with barriers (storage.Write.Durable) and of
// Placing: a rel named once in each segment written twice, its last text
// landed and, where the Landing fails, its first before-image back; a
// rel twice in one segment refused; Placing called at most once, its func
// once after it, before the hook; and a reader Placing keeps out never
// sees a task in no file while a landing moves it between two files.

package storagetest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/storage"
)

// PlacingFailer: a store under test whose placing of rel fails, as its
// disk would, once its writes are being placed (the git store's test
// hook): how the contract fails a Landing part way in a store that places
// files one by one. A store without it fails such a Landing with a Body
// that fails (one transaction: its rows rolled back).
type PlacingFailer interface {
	FailPlacing(rel string)
}

// landSegmentsTwice: a rel named before a barrier and again after it is
// written twice, its last text standing, named once in Written and
// Changed; twice in one segment still refuses, also beside a barrier.
func landSegmentsTwice(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	d, err := st.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/notes/a.md", Text: Text("# A 1\n")}, {Rel: "main/notes/c.md", Text: Text("# C\n"), Durable: true}, {Rel: "main/notes/a.md", Text: Text("# A 2\n")},
	}, Expect: []storage.Expect{{Rel: "main/notes/c.md"}}})
	if err != nil || !slices.Equal(d.Written, []string{"main/notes/a.md", "main/notes/c.md"}) {
		t.Fatalf("%+v, %v; want a.md and c.md written, each once", d, err)
	}
	if slices.Sort(d.Changed); !slices.Equal(d.Changed, []string{"main/notes/a.md", "main/notes/c.md"}) {
		t.Errorf("changed %q", d.Changed)
	}
	if text, stamp, err := st.Read(ctx, "main/notes/a"); err != nil || text != "# A 2\n" || stamp != d.At["main/notes/a.md"] {
		t.Errorf("main/notes/a: %q at %v, %v; want the second text at %v", text, stamp, err, d.At["main/notes/a.md"])
	}
	was := landTexts(t, ctx, st)
	for name, writes := range map[string][]storage.Write{
		"before the barrier": {{Rel: "main/notes/a.md", Text: Text("1")}, {Rel: "main/notes/a.md", Text: Text("2"), Durable: true}, {Rel: "main/notes/b.md", Text: Text("3")}},
		"after the barrier":  {{Rel: "main/notes/b.md", Text: Text("1"), Durable: true}, {Rel: "main/notes/a.md", Text: Text("2")}, {Rel: "main/notes/c.md", From: "main/notes/a.md"}},
	} {
		if d, err := st.Land(ctx, storage.Landing{User: "alice", Writes: writes}); !errors.Is(err, storage.ErrBadName) || len(d.Written) != 0 {
			t.Errorf("%s: %+v, %v; want ErrBadName", name, d, err)
		}
	}
	if now := landTexts(t, ctx, st); !maps.Equal(now, was) {
		t.Errorf("written though refused: %q, was %q", now, was)
	}
}

// landSegmentsTakenBack: a Landing that writes a rel before its barrier
// and again after it, and fails at a later write, leaves every rel as
// it was before the Landing: the twice-written one at its first
// before-image (its text: a file put back may have another stamp), the
// one it made gone.
func landSegmentsTakenBack(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	was := landTexts(t, ctx, st)
	last := storage.Write{Rel: "main/notes/b.md", Size: 1, Body: func(io.Writer) error { return errors.New("the source failed") }}
	if f, ok := st.(PlacingFailer); ok {
		f.FailPlacing("main/notes/b.md")
		last = storage.Write{Rel: "main/notes/b.md", Text: Text("# B 2\n")}
	}
	d, err := st.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/notes/a.md", Text: Text("# A 1\n")}, {Rel: "main/notes/new.md", Text: Text("new"), Durable: true},
		{Rel: "main/notes/a.md", Text: Text("# A 2\n")}, last,
	}})
	if err == nil || errors.Is(err, storage.ErrNotCommitted) || len(d.Written) != 0 || d.Version != "" {
		t.Errorf("%+v, %v; want the write's own error, nothing written", d, err)
	}
	if now := landTexts(t, ctx, st); !maps.Equal(segmentsTexts(now), segmentsTexts(was)) {
		t.Errorf("left after the failure: %q, was %q", now, was)
	}
	if len(h.calls()) != 0 {
		t.Errorf("the hook was called for a failed Land: %+v", h.calls())
	}
}

// segmentsTexts: landTexts' texts without their stamps (a file put back
// is the same file, its stamp may not be: the git store's set-aside).
func segmentsTexts(texts map[string]string) map[string]string {
	out := map[string]string{}
	for slug, text := range texts {
		out[slug] = text[:strings.LastIndex(text, "@")]
	}
	return out
}

// landPlacingOnce: a Landing that lands calls its Placing once and the
// func it returned once, after it and before the hook; one refused
// before its writes go in (a bad name, an Expect that doesn't hold, a
// removal of what isn't there) calls neither.
func landPlacingOnce(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	for name, l := range map[string]storage.Landing{
		"a version":  {User: "alice", Writes: []storage.Write{{Rel: "main/notes/c.md", Text: Text("C")}}},
		"a bad name": {Writes: []storage.Write{{Rel: "main/_x/page.md", Text: Text("x")}}},
		"a changed":  {Writes: []storage.Write{{Rel: "main/index.md", Text: Text("x")}}, Expect: []storage.Expect{{Rel: "main/index.md"}}},
		"not there":  {Writes: []storage.Write{{Rel: "main/notes/missing.md"}}},
	} {
		var calls []string
		hooks := len(h.calls())
		l.Placing = func() func() {
			calls = append(calls, fmt.Sprintf("placing %d", len(h.calls())-hooks))
			return func() { calls = append(calls, fmt.Sprintf("placed %d", len(h.calls())-hooks)) }
		}
		d, err := st.Land(ctx, l)
		want := []string(nil)
		if name == "a version" {
			want = []string{"placing 0", "placed 0"}
		}
		if (name == "a version") != (err == nil) || !slices.Equal(calls, want) {
			t.Errorf("%s: %+v, %v; called %q, want %q (each before the hook)", name, d, err, calls, want)
		}
	}
}

// landPlacingTakenBack: a Landing that fails once its writes go in calls
// the func Placing returned exactly once, where it called Placing (the
// git store, failing at a placing: PlacingFailer, taken back); one that
// fails before (a Body that fails: the SQLite store's insert, the git
// store's staging) calls neither.
func landPlacingTakenBack(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	last := storage.Write{Rel: "main/notes/fails.md", Size: 1, Body: func(io.Writer) error { return errors.New("the source failed") }}
	want := []string(nil)
	if f, ok := st.(PlacingFailer); ok {
		f.FailPlacing("main/notes/fails.md")
		last, want = storage.Write{Rel: "main/notes/fails.md", Text: Text("F")}, []string{"placing", "placed"}
	}
	var calls []string
	d, err := st.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/notes/a.md", Text: Text("# A 2\n"), Durable: true}, last,
	}, Placing: func() func() {
		calls = append(calls, "placing")
		return func() { calls = append(calls, "placed") }
	}})
	if err == nil || len(d.Written) != 0 || !slices.Equal(calls, want) {
		t.Errorf("%+v, %v; called %q, want %q", d, err, calls, want)
	}
}

// landPlacingReaders: a task (a line "t") moved between two files again
// and again, the gain before the barrier and the loss after it, Placing
// holding a view a reader takes to read both files, the file that gains
// it first: the reader finds the task in one of them every time.
func landPlacingReaders(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	files := [2]string{"main/notes/a", "main/notes/b"}
	if _, err := st.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/notes/a.md", Text: Text("t\n")}, {Rel: "main/notes/b.md", Text: Text("\n")},
	}}); err != nil {
		t.Fatal(err)
	}
	var view sync.RWMutex
	done := make(chan struct{})
	missed := make(chan string, 1)
	var reads sync.WaitGroup
	reads.Go(func() {
		for n := 0; ; n++ {
			select {
			case <-done:
				return
			default:
			}
			view.RLock()
			first, _, err1 := st.Read(ctx, files[n%2])
			second, _, err2 := st.Read(ctx, files[(n+1)%2])
			view.RUnlock()
			if err := errors.Join(err1, err2); err != nil || !strings.Contains(first+second, "t") {
				select {
				case missed <- fmt.Sprintf("read %d: %q then %q, %v", n, first, second, err):
				default:
				}
			}
		}
	})
	for n := range 60 {
		to, from := files[(n+1)%2], files[n%2]
		if _, err := st.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{
			{Rel: to + ".md", Text: Text("t\n"), Durable: true}, {Rel: from + ".md", Text: Text("\n")},
		}, Placing: func() func() { view.Lock(); return view.Unlock }}); err != nil {
			t.Fatal(err)
		}
	}
	close(done)
	reads.Wait()
	select {
	case m := <-missed:
		t.Errorf("a reader saw the task in no file: %s", m)
	default:
	}
}
