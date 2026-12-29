package store

import (
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// Whatever ZONE_SYNC says, an upload's bytes are on disk before the part
// after them lands (their part's last write a barrier), so a crash of the
// host never leaves the old copy gone and the new one not written; and a
// round that ends at a barrier ends at one in each store it writes, not
// only in the store its last write lies in.
func TestSequencePartsEndAtABarrier(t *testing.T) {
	t.Parallel()
	old := routedText("main/_uploads/old.png", "png")
	for name, c := range map[string]struct {
		writes []storage.Write
		want   []bool // by part: its last write is a barrier
	}{
		"bytes in the first round": {[]storage.Write{sequenceUpload("dev/_uploads/new.png"), {Rel: old.Rel}}, []bool{true, false}},
		"bytes after a text of theirs in another store": {[]storage.Write{
			routedText("main/a.md", "a\n"), routedText("dev/a.md", "a\n"), sequenceUpload("dev/_uploads/new.png")}, []bool{true, false}},
		"bytes of a later round, before its barrier": {[]storage.Write{
			sequenceBarrier(routedText("main/a.md", "a\n")), routedText("dev/a.md", "a\n"), sequenceUpload("dev/_uploads/new.png"),
			sequenceBarrier(routedText("dev/b.md", "b\n")), {Rel: old.Rel}}, []bool{true, true, false}},
		"bytes of a later round, at its barrier": {[]storage.Write{
			sequenceBarrier(routedText("main/a.md", "a\n")), routedText("dev/a.md", "a\n"),
			sequenceBarrier(sequenceUpload("dev/_uploads/new.png")), {Rel: old.Rel}}, []bool{true, true, false}},
		"a round of two stores": {[]storage.Write{
			routedText("dev/a.md", "a\n"), sequenceBarrier(routedText("main/a.md", "a\n")), {Rel: old.Rel}}, []bool{true, true, false}},
	} {
		t.Run(name, func(t *testing.T) {
			st, _, _, _ := routedStore(t)
			if _, err := st.LandWrites(t.Context(), Landing{Message: "Add old", Writes: []storage.Write{old}}); err != nil {
				t.Fatal(err)
			}
			var got []bool
			st.Steps = func(step Step, l Landing) error {
				if step == StepPart {
					got = append(got, l.Writes[len(l.Writes)-1].Durable)
				}
				return nil
			}
			if _, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: c.writes}, sequenceSays(SequenceTasks)); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("the parts end at a barrier: %v, want %v", got, c.want)
			}
		})
	}
}
