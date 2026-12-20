// The intent of a sequence (LandSequence across stores): what it will
// land, written in Zonewiki's own folder before its first part and noted
// after each, so that a stop between two parts leaves a record the start
// can finish forward from; removed once the last part is landed.
//
// .zone/sequences/<id>/, mode 0700, each file 0600 and written whole and
// durably (atomicfile.WriteDurable): part-<n>.json for each part n >= 2
// (partFile: the part as it lands, its texts and what its expects read),
// written first; then intent.json (intentFile), rewritten at each note.
// Part 1 is not recorded: where it didn't land, nothing happened.

package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// The steps of a sequence, where a test (Steps) or the fault matrix may
// stop it as a kill would: what is on disk then is what the start finds.
const (
	StepIntent Step = "intent" // the intent written, part 1 not yet landed
	StepPart   Step = "part"   // a part landed and noted, the next not yet
)

// sequencesFolder: the folder in .zone of the open sequences' intents.
const sequencesFolder = "sequences"

// intentFormat: the format of intent.json written here.
const intentFormat = 1

// The states of a part in intent.json: not yet landed (or failed, to be
// tried again); landed with a version; in place without one
// (storage.ErrNotCommitted); refused as its files weren't as read, never
// tried again.
const (
	partPending = "pending"
	partLanded  = "landed"
	partWritten = "written"
	partLeft    = "left"
)

// intentFile: intent.json.
type intentFile struct {
	Format int          `json:"format"`
	ID     string       `json:"id"`
	Kind   string       `json:"kind"`
	User   string       `json:"user"`
	At     string       `json:"at"`
	Pairs  [][2]string  `json:"pairs"`
	Parts  []intentPart `json:"parts"`
}

// intentPart: a part's line in intent.json: its store, the store's head
// when the intent was made, its state and the version it landed as.
type intentPart struct {
	Store   storage.StoreKey `json:"store"`
	Before  string           `json:"before"`
	State   string           `json:"state"`
	Version string           `json:"version"`
}

// partFile: part-<n>.json, a part as it is landed.
type partFile struct {
	Store   storage.StoreKey `json:"store"`
	User    string           `json:"user"`
	Email   string           `json:"email"`
	Message string           `json:"message"`
	Quiet   bool             `json:"quiet"`
	Writes  []partWrite      `json:"writes"`
	Expect  []partExpect     `json:"expect"`
	Also    []string         `json:"also"`
}

// partWrite: a write of a part: its text (null with no From: a removal),
// or the file it moves From within the store.
type partWrite struct {
	Rel     string  `json:"rel"`
	From    string  `json:"from,omitempty"`
	Text    *string `json:"text"`
	Durable bool    `json:"durable"`
	MayFail bool    `json:"mayFail"`
}

// partExpect: an expect of a part: the sha256 of its file's bytes as
// read before the intent was written, "" for "not there".
type partExpect struct {
	Rel    string `json:"rel"`
	SHA256 string `json:"sha256"`
}

// sequenceIntent: an intent written, to be noted and removed.
type sequenceIntent struct {
	dir string
	f   intentFile
}

// beginSequence: the intent of the sequence id of parts (l cut, with
// seq) written, after every part's Expect is read as it is now
// (sequenceRead) and each store's head: refused before anything is
// written where an Expect doesn't hold (storage.ErrChanged) or can't be
// read, or a head can't be told; and where a part after the first holds
// an upload's bytes (they can't be recorded). A write that fails takes
// back what it wrote.
func (st *Store) beginSequence(ctx context.Context, id string, seq Sequence, l Landing, parts []seqPart) (*sequenceIntent, error) {
	pages, err := st.openPagesNow()
	if err != nil {
		return nil, err
	}
	files := make([]partFile, len(parts))
	in := &sequenceIntent{dir: st.StatePath(sequencesFolder, id), f: intentFile{Format: intentFormat, ID: id, Kind: seq.Kind,
		User: l.User, At: st.Now().UTC().Format(time.RFC3339), Pairs: seq.Pairs}}
	for i, p := range parts {
		if files[i], err = st.recordPart(ctx, pages, p, i == 0); err != nil {
			return nil, err
		}
		h, err := pages.HistoryOf(p.Key)
		if err != nil {
			return nil, fmt.Errorf("a sequence's store %q: %w: refused, nothing written", p.Key, err)
		}
		head, err := h.Head(ctx)
		if err != nil {
			return nil, fmt.Errorf("a sequence's store %q, its head: %w: refused, nothing written", p.Key, err)
		}
		in.f.Parts = append(in.f.Parts, intentPart{Store: p.Key, Before: string(head), State: partPending})
	}
	if err := in.write(files); err != nil {
		if rerr := in.remove(); rerr != nil {
			err = errors.Join(err, rerr)
		}
		return nil, fmt.Errorf("a sequence's intent: %w: nothing landed", err)
	}
	return in, nil
}

// recordPart: p as part-<n>.json records it, each Expect read now and
// held to its stamp; first: p is the first part, whose writes may hold
// an upload's bytes (it isn't recorded).
func (st *Store) recordPart(ctx context.Context, pages Pages, p seqPart, first bool) (partFile, error) {
	_, email := versionAuthor(p.l.User)
	f := partFile{Store: p.Key, User: p.l.User, Email: email, Message: p.l.Message, Quiet: p.l.Quiet}
	for _, e := range p.l.Expect {
		sum, at, err := sequenceRead(ctx, pages, e.Rel)
		switch {
		case err != nil:
			return partFile{}, fmt.Errorf("a sequence's %q can't be read: %w: refused, nothing written", e.Rel, err)
		case at != e.At:
			return partFile{}, fmt.Errorf("a sequence's %q: %w: refused, nothing written", e.Rel, storage.ErrChanged)
		}
		f.Expect = append(f.Expect, partExpect{Rel: e.Rel, SHA256: sum})
	}
	for _, w := range p.l.Writes {
		if w.Body != nil && !first {
			return partFile{}, fmt.Errorf("a sequence's upload %q after its first part can't be recorded: refused, nothing written", w.Rel)
		}
		f.Writes = append(f.Writes, partWrite{Rel: w.Rel, From: w.From, Text: w.Text, Durable: w.Durable, MayFail: w.MayFail})
	}
	also, err := st.pathRels(p.l.Message, p.l.Paths)
	if err != nil {
		return partFile{}, err
	}
	f.Also = append(also, p.l.Also...)
	return f, nil
}

// sequenceRead: the sha256 of the wiki's rel's bytes and its stamp, as
// pages hold it now: a page's text (Read, its slug rel without ".md"),
// else a file's bytes (Files' Open); "" and the zero Stamp where neither
// is there. Any other error is returned, never "not there".
func sequenceRead(ctx context.Context, pages Pages, rel string) (string, storage.Stamp, error) {
	if slug, ok := strings.CutSuffix(rel, ".md"); ok {
		text, at, err := pages.Read(ctx, slug)
		switch {
		case err == nil:
			sum := sha256.Sum256([]byte(text))
			return hex.EncodeToString(sum[:]), at, nil
		case !errors.Is(err, storage.ErrNotExist):
			return "", storage.Stamp{}, err
		}
	}
	f, err := pages.Files().Open(ctx, rel)
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return "", storage.Stamp{}, nil
	case err != nil:
		return "", storage.Stamp{}, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", storage.Stamp{}, err
	}
	return hex.EncodeToString(h.Sum(nil)), f.Info().At, nil
}

// openPagesNow: the wiki's pages as OpenPages opened them for its
// folder; an error where it hasn't (nothing to read the expects from).
func (st *Store) openPagesNow() (Pages, error) {
	st.pageStore.Lock()
	defer st.pageStore.Unlock()
	if st.pageStore.pages == nil || st.pageStore.data != st.Cfg.Data {
		return nil, fmt.Errorf("the pages' store isn't open for %s: a sequence refused, nothing written", st.Cfg.Data)
	}
	return st.pageStore.pages, nil
}

// write: the intent's folder made (0700), files as part-<n>.json for
// n >= 2, then intent.json.
func (in *sequenceIntent) write(files []partFile) error {
	if err := os.MkdirAll(in.dir, 0o700); err != nil {
		return err
	}
	for i := 1; i < len(files); i++ {
		if err := writeJSONDurable(filepath.Join(in.dir, fmt.Sprintf("part-%d.json", i+1)), files[i]); err != nil {
			return err
		}
	}
	return writeJSONDurable(filepath.Join(in.dir, "intent.json"), in.f)
}

// note: part i's state and version written into intent.json.
func (in *sequenceIntent) note(i int, state string, version storage.Version) error {
	in.f.Parts[i].State, in.f.Parts[i].Version = state, string(version)
	if err := writeJSONDurable(filepath.Join(in.dir, "intent.json"), in.f); err != nil {
		return fmt.Errorf("a sequence's intent, noting its part in the store %q: %w", in.f.Parts[i].Store, err)
	}
	return nil
}

// stop: the parts from i on noted left, never to be landed (a write
// before them failed: what it couldn't gain stays where it was), then
// the intent removed; where the removal fails they stay left.
func (in *sequenceIntent) stop(i int) error {
	for j := i; j < len(in.f.Parts); j++ {
		in.f.Parts[j].State = partLeft
	}
	err := writeJSONDurable(filepath.Join(in.dir, "intent.json"), in.f)
	if rerr := in.remove(); rerr != nil {
		return errors.Join(err, rerr)
	}
	return nil
}

// remove: the intent's folder taken away.
func (in *sequenceIntent) remove() error { return os.RemoveAll(in.dir) }

// done: the intent removed where every part is in place, logged where
// that fails (all landed: the start removes it); kept where one is
// pending or left, for the start or an admin.
func (in *sequenceIntent) done() {
	for _, p := range in.f.Parts {
		if p.State != partLanded && p.State != partWritten {
			return
		}
	}
	if err := in.remove(); err != nil {
		oplog.Logf("a sequence %s landed, its intent not removed: %v", in.f.ID, err)
	}
}

// writeJSONDurable: v as JSON in the file path (0600), durably.
func writeJSONDurable(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.WriteDurable(path, string(b)+"\n", 0o600)
}
