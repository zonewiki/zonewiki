// .zone/sequences, where a space's deletion for good keeps its record
// (spaceintent.go): one folder each, <id>/intent.json, mode 0700, the file
// 0600 and written whole and durably (atomicfile.WriteDurable). A change
// across stores (LandSequence) keeps none. Zonewiki 0.10 did, and the first
// start after it sets those it left open aside (DropSequences).

package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"path/filepath"
	"zonewiki/internal/atomicfile"
)

// sequencesFolder: the folder in .zone of the open records.
const sequencesFolder = "sequences"

// sequenceIntent: a record in .zone/sequences: the wiki's folder, its own,
// and what it says, nil where it can't be read whole.
type sequenceIntent struct {
	top, dir string
	space    *spaceIntentFile
}

// remove: the intent's folder taken away, intent.json first: a reader
// beside it, or a start after a stop in it, finds no intent
// (errNoIntent), never half a record. An error where
// intent.json can't be removed, all of it kept, or where only the
// folder can't: the intent is gone then (its error says so), what is
// left none to every reader and the next start's to remove (DropSequences). All of it
// kept where a space's folder is still in it (erasedSpaceDir), its
// intent there or lost: those bytes are EraseSpaceBytes' alone to delete.
func (in *sequenceIntent) remove() error {
	if _, err := os.Lstat(filepath.Join(in.dir, erasedSpaceDir)); err == nil {
		return fmt.Errorf("a space's folder is still in %s: kept", in.dir)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Remove(filepath.Join(in.dir, "intent.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.RemoveAll(in.dir); err != nil {
		return fmt.Errorf("its intent is removed, its folder is left for the next start: %w", err)
	}
	return nil
}

// writeJSONDurable: v as JSON in the file path (0600), durably.
func writeJSONDurable(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.WriteDurable(path, string(b)+"\n", 0o600)
}

// errNoIntent: a folder of .zone/sequences has no intent.json: it stopped
// before that was written, or it ended (remove): it holds nothing back.
var errNoIntent = errors.New("no intent.json")

// sequenceEntry: a folder in .zone/sequences: its name and what readSequence
// gave (in never nil, whole only where err is nil).
type sequenceEntry struct {
	id  string
	in  *sequenceIntent
	err error
}

// sequenceEntries: the one reader of .zone/sequences: each folder in it,
// one a link leads to as well, by name, read as the caller comes to it, an error of its own beside it
// (errNoIntent too): what one means is the caller's to decide. None where
// .zone/sequences isn't there; its error, as it is, where it can't be
// listed. A stray entry is passed over, said in the log (sayStray).
func (st *Store) sequenceEntries() (iter.Seq[sequenceEntry], error) {
	top := st.StatePath(sequencesFolder)
	es, err := os.ReadDir(top)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return func(yield func(sequenceEntry) bool) {
		for _, d := range es {
			if fi, err := os.Stat(filepath.Join(top, d.Name())); !d.IsDir() && (err != nil || !fi.IsDir()) {
				st.sayStray(top, d.Name())
				continue
			}
			e := sequenceEntry{id: d.Name()}
			if e.in, e.err = readSequence(st.Cfg.Data, filepath.Join(top, e.id)); !yield(e) {
				return
			}
		}
	}, nil
}

// readSequence: the record in dir (of the wiki in top), a space's deletion
// (readSpaceIntent); errNoIntent only where intent.json isn't there. Any other
// error where it can't be read whole as one, a change across spaces of 0.10
// that no start has set aside too (DropSequences): never read as none.
func readSequence(top, dir string) (*sequenceIntent, error) {
	in := &sequenceIntent{top: top, dir: dir}
	b, err := os.ReadFile(filepath.Join(dir, "intent.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return in, errNoIntent
	case err != nil:
		return in, err
	}
	if kind, err := intentKind(b); err == nil && isDroppedKind(kind) {
		return in, errors.New("a change across spaces that Zonewiki 0.10 left open: the next start sets its record aside")
	}
	return in, readSpaceIntent(in, b)
}

// decodeJSON: b read into v, a field v doesn't know or anything after
// its one value refused.
func decodeJSON(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("more than its one value")
	}
	return nil
}
