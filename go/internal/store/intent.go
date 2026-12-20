// The intent of a sequence (LandSequence across stores): what it will
// land, written in Zonewiki's own folder before its first part and noted
// after each, so that a stop between two parts leaves a record the start
// can finish forward from; removed once the last part is landed.
//
// .zone/sequences/<id>/, mode 0700, each file 0600 and written whole and
// durably (atomicfile.WriteDurable): part-<n>.json for each part
// (partFile: the part as it lands, its texts and what its expects read),
// written first; then intent.json (intentFile), rewritten at each note.
// Part 1 is recorded too, so the start tells by its files alone whether
// it landed; where it didn't, nothing happened (FinishSequences).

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
	"slices"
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

// partWrite: a write of a part: its text (null with no From and no
// Upload: a removal), the file it moves From within the store, or an
// upload's bytes (a Body, part 1's only) by their size: the end state
// the start judges it by, never landed again (its bytes aren't kept).
type partWrite struct {
	Rel     string  `json:"rel"`
	From    string  `json:"from,omitempty"`
	Text    *string `json:"text"`
	Upload  *int64  `json:"upload,omitempty"`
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
	top, dir string // the wiki's folder, the intent's
	f        intentFile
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
	in := &sequenceIntent{top: st.Cfg.Data, dir: st.StatePath(sequencesFolder, id), f: intentFile{Format: intentFormat, ID: id, Kind: seq.Kind,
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
		now, err := sequenceRead(ctx, pages, e.Rel)
		switch {
		case err != nil:
			return partFile{}, fmt.Errorf("a sequence's %q can't be read: %w: refused, nothing written", e.Rel, err)
		case now.at != e.At:
			return partFile{}, fmt.Errorf("a sequence's %q: %w: refused, nothing written", e.Rel, storage.ErrChanged)
		}
		f.Expect = append(f.Expect, partExpect{Rel: e.Rel, SHA256: now.sum})
	}
	for _, w := range p.l.Writes {
		pw := partWrite{Rel: w.Rel, From: w.From, Text: w.Text, Durable: w.Durable, MayFail: w.MayFail}
		if w.Body != nil {
			if !first {
				return partFile{}, fmt.Errorf("a sequence's upload %q after its first part can't be recorded: refused, nothing written", w.Rel)
			}
			pw.Upload = &w.Size
		}
		f.Writes = append(f.Writes, pw)
	}
	also, err := st.pathRels(p.l.Message, p.l.Paths)
	if err != nil {
		return partFile{}, err
	}
	f.Also = append(also, p.l.Also...)
	return f, nil
}

// fileNow: a wiki file as sequenceRead reads it: the sha256 of its
// bytes ("" where it isn't there), its stamp and its size.
type fileNow struct {
	sum  string
	at   storage.Stamp
	size int64
}

// sequenceRead: the wiki's rel as pages hold it now: a page's text
// (Read, its slug rel without ".md"), else a file's bytes (Files'
// Open); "" and the zero Stamp where neither is there. Any other error
// is returned, never "not there".
func sequenceRead(ctx context.Context, pages Pages, rel string) (fileNow, error) {
	if slug, ok := strings.CutSuffix(rel, ".md"); ok {
		text, at, err := pages.Read(ctx, slug)
		switch {
		case err == nil:
			sum := sha256.Sum256([]byte(text))
			return fileNow{sum: hex.EncodeToString(sum[:]), at: at, size: int64(len(text))}, nil
		case !errors.Is(err, storage.ErrNotExist):
			return fileNow{}, err
		}
	}
	f, err := pages.Files().Open(ctx, rel)
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return fileNow{}, nil
	case err != nil:
		return fileNow{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return fileNow{}, err
	}
	return fileNow{sum: hex.EncodeToString(h.Sum(nil)), at: f.Info().At, size: n}, nil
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

// write: the intent's folder made (0700) and synced up to the wiki's,
// files as part-<n>.json, then intent.json.
func (in *sequenceIntent) write(files []partFile) error {
	if err := os.MkdirAll(in.dir, 0o700); err != nil {
		return err
	}
	if err := atomicfile.SyncDirs(in.top, in.dir); err != nil { // its name in .zone/sequences (and those made above) outlive a crash
		return err
	}
	for i := range files {
		if err := writeJSONDurable(filepath.Join(in.dir, fmt.Sprintf("part-%d.json", i+1)), files[i]); err != nil {
			return err
		}
	}
	return writeJSONDurable(filepath.Join(in.dir, "intent.json"), in.f)
}

// note: part i's state and version written into intent.json, and the
// parts at left noted left (never to be landed) in the same write.
func (in *sequenceIntent) note(i int, state string, version storage.Version, left []int) error {
	in.f.Parts[i].State, in.f.Parts[i].Version = state, string(version)
	for _, j := range left {
		in.f.Parts[j].State = partLeft
	}
	if err := writeJSONDurable(filepath.Join(in.dir, "intent.json"), in.f); err != nil {
		return fmt.Errorf("a sequence's intent, noting its part in the store %q: %w", in.f.Parts[i].Store, err)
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

// FinishSequences: the start's, for a wiki of several stores: each
// intent an earlier run left in .zone/sequences finished forward
// (finishSequence), in the order of their ids, each that can't be
// logged and kept as it is. Called before anything else lands, under
// the page writes' lock and then the task files' (the caller's: no
// sequence lands meanwhile). Under OneStore it isn't called: no
// sequence is ever written there. A folder that can't be listed
// finishes nothing.
func (st *Store) FinishSequences(ctx context.Context) {
	top := st.StatePath(sequencesFolder)
	es, err := os.ReadDir(top)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return
	case err != nil:
		oplog.Logf("The open sequences couldn't be listed, so none is finished: %v", err)
		return
	}
	for _, e := range es {
		if err := st.finishSequence(ctx, filepath.Join(top, e.Name())); err != nil {
			oplog.Logf("A sequence %s, kept as it is: %v", e.Name(), err)
		}
	}
}

// finishSequence: the intent in dir finished forward, its folder
// removed once every part is in place; an error, the folder kept with
// what was noted, where it can't be. A folder without intent.json is
// removed (nothing landed). Each part in order: landed or written as
// noted, or judged by its files (judgePart): in place, noted landed;
// as its expects read, landed now as recorded (its user, message and
// trailer); part 1 as read with every part pending: nothing happened,
// the folder removed. Anything else stops the walk with nothing after
// it landed: a part that can't be read or judged, isn't as either, or
// fails to land, a gain left, a store not the wiki's. So a loss lands
// only after every gain before it is in place.
func (st *Store) finishSequence(ctx context.Context, dir string) error {
	in, files, err := readSequence(st.Cfg.Data, dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return in.remove()
	case err != nil:
		return err
	}
	pages, err := st.openPagesNow()
	if err != nil {
		return err
	}
	keys := st.storeKeys()
	for i, p := range in.f.Parts {
		f := files[i]
		if judge, err := toJudge(p, f, keys); !judge {
			if err != nil {
				return err
			}
			continue
		}
		inPlace, expect, err := judgePart(ctx, pages, f)
		switch {
		case err != nil:
			return fmt.Errorf("its part in the store %q can't be judged: %w", p.Store, err)
		case inPlace:
			err = in.note(i, partLanded, "", nil)
		case expect == nil:
			return fmt.Errorf("its part in the store %q is neither as landed nor as read", p.Store)
		case i == 0 && !slices.ContainsFunc(in.f.Parts, func(p intentPart) bool { return p.State != partPending }):
			oplog.Logf("A sequence %s stopped before its first part landed: nothing happened", in.f.ID)
			return in.remove()
		default:
			err = st.replayPart(ctx, in, i, f, expect)
		}
		if err != nil {
			return err
		}
	}
	return in.remove()
}

// toJudge: whether part p (its file f) is to be judged by its files:
// pending, in a store of keys; false with nil where it is in place as
// noted or a loss left (the walk goes on), with an error where the walk
// stops (a gain left, a state not known, a store not the wiki's).
func toJudge(p intentPart, f partFile, keys []storage.StoreKey) (bool, error) {
	switch {
	case p.State == partLanded || p.State == partWritten:
		return false, nil
	case p.State == partLeft && f.loses():
		return false, nil
	case p.State == partLeft:
		return false, fmt.Errorf("its gain in the store %q was left, so nothing after it lands", p.Store)
	case p.State != partPending:
		return false, fmt.Errorf("its part in the store %q is %q", p.Store, p.State)
	case f.Store != p.Store || !slices.Contains(keys, p.Store):
		return false, fmt.Errorf("its part's store %q isn't one of the wiki's", p.Store)
	}
	return true, nil
}

// replayPart: f, part i of in, landed now with expect, as it was
// recorded, and noted; an error, nothing noted (still pending, tried at
// the next start), where it fails or one of its writes did.
func (st *Store) replayPart(ctx context.Context, in *sequenceIntent, i int, f partFile, expect []storage.Expect) error {
	l := Landing{User: f.User, Message: f.Message, Quiet: f.Quiet, Expect: expect, Also: f.Also}
	for _, w := range f.Writes {
		if w.Upload != nil {
			return fmt.Errorf("its part in the store %q holds an upload's bytes, which can't be landed again", f.Store)
		}
		l.Writes = append(l.Writes, storage.Write{Rel: w.Rel, Text: w.Text, From: w.From, Durable: w.Durable, MayFail: w.MayFail})
	}
	d, err := st.LandWrites(ctx, l)
	state := partLanded
	switch {
	case errors.Is(err, storage.ErrNotCommitted):
		state = partWritten
	case err != nil:
		return fmt.Errorf("its part in the store %q didn't land: %w", f.Store, err)
	case len(d.Failed) > 0:
		return fmt.Errorf("its part in the store %q landed without %v, so nothing after it lands", f.Store, d.Failed)
	}
	return in.note(i, state, d.Version, nil)
}

// readSequence: the intent in dir (of the wiki in top) and its part
// files; os.ErrNotExist where it has no intent.json; an error where
// that or a part file can't be read or is of a format not known.
func readSequence(top, dir string) (*sequenceIntent, []partFile, error) {
	in := &sequenceIntent{top: top, dir: dir}
	if err := readJSON(filepath.Join(dir, "intent.json"), &in.f); err != nil {
		return in, nil, err
	}
	if in.f.Format != intentFormat || len(in.f.Parts) == 0 {
		return in, nil, fmt.Errorf("an intent of the format %d with %d parts, not known", in.f.Format, len(in.f.Parts))
	}
	files := make([]partFile, len(in.f.Parts))
	for i := range files {
		if err := readJSON(filepath.Join(dir, fmt.Sprintf("part-%d.json", i+1)), &files[i]); err != nil {
			return in, nil, fmt.Errorf("its part %d: %w", i+1, err) // a missing part file is no missing intent
		}
	}
	return in, files, nil
}

// readJSON: the file path read into v; its read's error as it is.
func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// loses: f takes files away (as SequencePart.Loses: a part that
// removes never also puts).
func (f partFile) loses() bool {
	return slices.ContainsFunc(f.Writes, func(w partWrite) bool { return w.Text == nil && w.Upload == nil && w.From == "" })
}

// endFile: what a part leaves at a rel: taken away, bytes of a sha256
// ("" any: a move's from a file no expect read), or an upload's size
// (-1: none).
type endFile struct {
	gone bool
	sum  string
	size int64
}

// holds: n is as e.
func (e endFile) holds(n fileNow) bool {
	switch {
	case e.gone:
		return n.sum == ""
	case n.sum == "":
		return false
	case e.size >= 0:
		return n.size == e.size
	}
	return e.sum == "" || e.sum == n.sum
}

// judgePart: whether f's files hold what it leaves (each rel's last
// write, a MayFail one too: a missing upload is no gain in place); else
// its expects at the stamps read now where every one holds the sha256
// recorded, nil where one doesn't. An error where a file can't be read.
func judgePart(ctx context.Context, pages Pages, f partFile) (bool, []storage.Expect, error) {
	read := map[string]string{}
	for _, e := range f.Expect {
		read[e.Rel] = e.SHA256
	}
	end := map[string]endFile{}
	var rels []string
	set := func(rel string, e endFile) {
		if _, ok := end[rel]; !ok {
			rels = append(rels, rel)
		}
		end[rel] = e
	}
	for _, w := range f.Writes {
		switch {
		case w.Upload != nil:
			set(w.Rel, endFile{size: *w.Upload})
		case w.Text != nil:
			sum := sha256.Sum256([]byte(*w.Text))
			set(w.Rel, endFile{sum: hex.EncodeToString(sum[:]), size: -1})
		case w.From != "":
			moved, ok := end[w.From]
			if !ok {
				moved = endFile{sum: read[w.From], size: -1}
			}
			set(w.Rel, moved)
			set(w.From, endFile{gone: true})
		default:
			set(w.Rel, endFile{gone: true})
		}
	}
	inPlace := true
	for _, rel := range rels {
		now, err := sequenceRead(ctx, pages, rel)
		if err != nil {
			return false, nil, err
		}
		inPlace = inPlace && end[rel].holds(now)
	}
	if inPlace {
		return true, nil, nil
	}
	expect := []storage.Expect{}
	for _, e := range f.Expect {
		now, err := sequenceRead(ctx, pages, e.Rel)
		switch {
		case err != nil:
			return false, nil, err
		case now.sum != e.SHA256:
			return false, nil, nil
		}
		expect = append(expect, storage.Expect{Rel: e.Rel, At: now.at})
	}
	return false, expect, nil
}
