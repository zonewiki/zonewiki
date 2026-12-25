package taskfiles

import (
	"fmt"
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// Registries go behind the task files, in their order, and the last write
// alone is a barrier; the landing given is left as it is.
func TestRegistriesLast(t *testing.T) {
	f := newStore(t, "alice")
	w := func(rel string, durable bool) storage.Write { return storage.Write{Rel: rel, Durable: durable} }
	tl := TaskLanding{Writes: []storage.Write{w("main/_tasks/lists.json", true), w("~/alice/home/_tasks/lists.json", true),
		w("main/_tasks/tasks.json", false), w("~/alice/home/_tasks/tasks.json", false)}}
	said := func(ws []storage.Write) (out []string) {
		for _, w := range ws {
			out = append(out, fmt.Sprintf("%s %v", w.Rel, w.Durable))
		}
		return out
	}
	before := said(tl.Writes)
	want := []string{"main/_tasks/tasks.json false", "~/alice/home/_tasks/tasks.json false", "main/_tasks/lists.json false", "~/alice/home/_tasks/lists.json true"}
	if got := said(f.RegistriesLast(tl).Writes); !slices.Equal(got, want) {
		t.Errorf("the writes: %q", got)
	}
	if got := said(tl.Writes); !slices.Equal(got, before) {
		t.Errorf("the landing given changed: %q", got)
	}
	if got := said(f.RegistriesLast(TaskLanding{Writes: tl.Writes[2:]}).Writes); !slices.Equal(got, before[2:]) {
		t.Errorf("without registries: %q", got)
	}
}
