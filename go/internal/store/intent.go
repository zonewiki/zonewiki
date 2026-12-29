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
// it landed; one stopped while its files were being placed is landed as
// recorded where they allow it, else left for an admin, and where none of
// them was placed, nothing happened (finishFirst).

package store

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// The steps of a sequence, where a test (Steps) or the fault matrix may
// stop it as a kill would: what is on disk then is what the start finds.
const (
	// StepIntent: the intent written, part 1 not yet landed. Open to wikitest,
	// whose tests stop a sequence there.
	//
	//zone:door wikitest
	StepIntent Step = "intent"
	// StepPart: a part landed and noted, the next not yet. Open to wikitest,
	// whose tests stop a sequence there.
	//
	//zone:door wikitest
	StepPart Step = "part"
	// StepLand: a later part about to land: a stop there fails it as its
	// landing would, nothing placed. Open to wikitest, whose tests stop a
	// sequence there.
	//
	//zone:door wikitest
	StepLand Step = "land"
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
	// Back: the ids of the tasks a later write put back into the file
	// the sequence's loss was to take them from, while that loss was
	// left or its file no longer held them (GiveBack): no longer what
	// the sequence moved (access.openTaskMoves).
	Back []string `json:"back,omitempty"`
	// Copies: by the id of a task moved, whether a start found its new copy
	// (copiesLost, SettleCopies): true, its old copy is hidden for good; false,
	// it is shown until a later start finds the new one; none noted, hidden.
	Copies map[string]bool `json:"copies,omitempty"`
}

// intentPart: a part's line in intent.json: its store, the store's head
// when the intent was made, its state and the version it landed as;
// where the start left it for a reason other than its files, that
// reason (leftWhy's); on a loss left behind a gain that failed,
// whyGainFailed; on one that was taken back in part, whyTakenBack; and
// on a part landed though a MayFail write of it
// failed, whyWriteFailed, or whose moved tasks are gone since
// (whyCopyGone, whyCopyClosed): logged at each later start (logLeft),
// shown on the admin page (OpenSequences).
type intentPart struct {
	Store   storage.StoreKey `json:"store"`
	Before  string           `json:"before"`
	State   string           `json:"state"`
	Version string           `json:"version"`
	Why     string           `json:"why,omitempty"`
}

// The reasons noted in an intentPart's Why: on a gain whose MayFail
// write failed (landParts), and on the losses left after a gain that
// didn't land whole (that one, or one left), as what they would take
// away may be the only copy; on a later part taken back in part
// (landParts), whose cause is no change of its files; on a part the start leaves as an upload it
// puts isn't there (judgePart).
const (
	whyWriteFailed = "a write of it failed: some of its files aren't there"
	whyGainFailed  = "a part before it didn't land whole: its files may be the only copy, keep them"
	whyTakenBack   = "a write of it failed and couldn't be taken back whole"
	whyUploadLost  = "an upload it puts isn't there, and its bytes can't be landed again"
)

// partFile: part-<n>.json, a part as it is landed.
type partFile struct {
	Store   storage.StoreKey `json:"store"`
	User    string           `json:"user"`
	Email   string           `json:"email"`
	Message string           `json:"message"`
	Quiet   bool             `json:"quiet"`
	Writes  []partWrite      `json:"writes"`
	Expect  []partExpect     `json:"expect"`
	Also    []string         `json:"also"` // rels, the Landing's Paths and Also
}

// partWrite: a write of a part: its text (null with no From and no
// Upload: a removal), the file it moves From within the store, or an
// upload's bytes (a Body), marked by their sha256: never
// landed again (its bytes aren't kept), judged in place where the file
// at Rel has exactly that sha256.
type partWrite struct {
	Rel     string  `json:"rel"`
	From    string  `json:"from,omitempty"`
	Text    *string `json:"text"`
	Upload  string  `json:"upload,omitempty"`
	Durable bool    `json:"durable"`
	MayFail bool    `json:"mayFail"`
}

// partExpect: an expect of a part: the sha256 of its file's bytes as
// read before the intent was written, "" for "not there", or as a part
// before it puts them (restsOn; an older record has none of these:
// its part is landed over whatever is there).
type partExpect struct {
	Rel    string `json:"rel"`
	SHA256 string `json:"sha256"`
}

// sequenceIntent: an intent written, to be noted and removed.
type sequenceIntent struct {
	top, dir string // the wiki's folder, the intent's
	f        intentFile
	space    *spaceIntentFile // where it is a space's (SequenceSpace): f is empty
}

// beginSequence: the intent of the sequence id of parts (l cut, with
// seq) written, after every part's Expect is read as it is now
// (sequenceRead), with what it finds of the parts before it (restsOn), and
// each store's head, whose line in its saved note is synced (syncSavedOf),
// and the files it found (syncFound): refused before anything is
// written where an Expect doesn't hold (storage.ErrChanged) or can't be
// read, a head can't be told, or git ignores a file it puts
// (ignoredRefused). A write that fails takes
// back what it wrote.
func (st *Store) beginSequence(ctx context.Context, id string, seq Sequence, l Landing, parts []seqPart) (*sequenceIntent, error) {
	pages, err := st.openPagesNow()
	if err != nil {
		return nil, err
	}
	files := make([]partFile, len(parts))
	in := &sequenceIntent{top: st.Cfg.Data, dir: st.StatePath(sequencesFolder, id), f: intentFile{Format: intentFormat, ID: id, Kind: seq.Kind,
		User: l.User, At: st.Now().UTC().Format("2006-01-02T15:04:05.000Z07:00"), Pairs: seq.Pairs}} // all of one length: they sort as text (sequenceEntry.at, overShown)
	for i := range parts {
		p := &parts[i]
		if files[i], err = st.recordPart(ctx, pages, p); err != nil {
			return nil, err
		}
		if err := st.SequenceHistoryRefused(p.Key); err != nil {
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
		if err := st.ignoredRefused(p); err != nil {
			return nil, err
		}
		in.f.Parts = append(in.f.Parts, intentPart{Store: p.Key, Before: string(head), State: partPending})
	}
	if err := st.syncSavedOf(in.f.Parts); err != nil {
		return nil, err
	}
	if err := st.syncFound(files); err != nil {
		return nil, err
	}
	for i := range parts {
		files[i].Expect = append(files[i].Expect, restsOn(files, i)...)
	}
	if err := in.write(files); err != nil {
		if rerr := in.remove(); rerr != nil {
			err = errors.Join(err, rerr)
		}
		return nil, fmt.Errorf("a sequence's intent: %w: nothing landed", err)
	}
	return in, nil
}

// syncSavedOf: the saved note of each store of parts on disk
// (gitstore.MendSaved), where the wiki syncs: the line that names the head
// just read closes the last landing there and may not be synced yet, and by it
// alone a start tells that a power cut took that commit (cutTook). An error
// where one can't be: nothing is written yet.
func (st *Store) syncSavedOf(parts []intentPart) error {
	if openStore != nil || !st.Cfg.Sync {
		return nil
	}
	st.CommitMu.Lock() // so that a landing beside this one has closed its line
	defer st.CommitMu.Unlock()
	done := map[storage.StoreKey]bool{}
	for _, p := range parts {
		if done[p.Store] {
			continue
		}
		done[p.Store] = true
		r := st.repoOf(p.Store)
		if r.noteSync.Runs() { // it may be told of an error that nobody else is then
			r.noteUnsure.Store(true)
		}
		if err := gitstore.MendSaved(r.dir(), &r.noteUnsure); err != nil {
			return fmt.Errorf("a sequence's store %q: %w: refused, nothing written", p.Store, err)
		}
	}
	return nil
}

// syncFound: every file files' expects found, to be taken away, written
// over or only rested on, and the folders that name them, on disk where the
// wiki syncs: a person's edit may be on none yet, and a power cut in the
// sequence would bring back the text before it, which the start can't tell
// from a later edit (judgePart). Where they found no file, the folder it
// would be in: a person may just have deleted it. Called after the expects
// are read, so that a file changed since fails its part's landing; one gone
// since is passed over, that landing's to say. An error where one can't be
// synced: nothing is written yet. The commit lock isn't held.
func (st *Store) syncFound(files []partFile) error {
	if openStore != nil || !st.Cfg.Sync {
		return nil
	}
	var paths []string
	for _, f := range files {
		for _, e := range f.Expect {
			paths = append(paths, filepath.Join(st.Cfg.Data, filepath.FromSlash(e.Rel)))
		}
	}
	if err := atomicfile.SyncFiles(st.Cfg.Data, paths...); err != nil {
		return fmt.Errorf("a sequence's files as found, not synced: %w: refused, nothing written", err)
	}
	return nil
}

// restsOn: the expects of part i of files at the rels a part before it puts
// a text at: that text, as the last of them leaves it. None at one whose
// put may fail, moves a file or holds an upload's bytes.
func restsOn(files []partFile, i int) []partExpect {
	var out []partExpect
	put := map[string]string{}
	for _, f := range files[:i] {
		for _, w := range f.Writes {
			delete(put, w.Rel)
			delete(put, w.From)
			if w.Text != nil && w.From == "" && !w.MayFail {
				sum := sha256.Sum256([]byte(*w.Text))
				put[w.Rel] = hex.EncodeToString(sum[:])
			}
		}
	}
	for _, w := range files[i].Writes {
		for _, rel := range []string{w.Rel, w.From} {
			if sum, ok := put[rel]; ok {
				out = append(out, partExpect{Rel: rel, SHA256: sum})
				delete(put, rel)
			}
		}
	}
	return out
}

// asRead: the parts after files' first, their expects without those at the
// rels a part before them writes (restsOn): what each read before anything
// landed, held to while the first part isn't in place.
func asRead(files []partFile) []partFile {
	written := map[string]bool{}
	out := slices.Clone(files)
	for i, f := range files {
		out[i].Expect = slices.DeleteFunc(slices.Clone(f.Expect), func(e partExpect) bool { return written[e.Rel] })
		for _, w := range f.Writes {
			written[w.Rel] = true
		}
	}
	return out[1:]
}

// SequenceHistoryRefused: a refusal (RefusedConflict, nothing
// written) where the store key keeps no history: the wiki keeps none,
// or the start set up no repository for it (GitSetup never ran), as the store holds it, no disk read; one
// (RefusedInvalid) in its own words where key is none of the wiki's
// stores, and the plain refusal where it is closed or not made yet, both as
// a landing there is told (keyOf).
// A sequence needs it: its start tells what landed by the commits after
// each store's head. Nil where it keeps one. Asked again by the checks of a
// move across stores (pages' historyAcrossRefused), so its dialog says it.
// Open to storetest, which asks it for the stores not made yet.
//
//zone:door storetest
func (st *Store) SequenceHistoryRefused(key storage.StoreKey) error {
	switch at, err := st.keyOf(path.Join(string(key), "index.md")); {
	case err != nil && !errors.Is(err, storage.ErrBadName):
		return err
	case err != nil || at != key:
		oplog.Logf("a sequence refused: %q is none of the wiki's stores", key)
		return refusal.Refuse(MsgSequenceNoStore)
	}
	if r := st.repoOf(key); st.Cfg.Caps.History && r.isSetUp(r.dir()) {
		return nil
	}
	oplog.Logf("a sequence refused: the store %q keeps no history", key)
	return refusal.RefuseAs(refusal.RefusedConflict, msgSequenceNoHistory)
}

// ignoredRefused: a refusal (RefusedConflict, nothing written) where git
// ignores a file p puts: its commit would leave it out without an error, and
// what p's sequence takes away then would be in no version of its new place.
// An error too where git can't say.
func (st *Store) ignoredRefused(p *seqPart) error {
	ignored, err := st.ignoredOf(p.Key, putRels(p.l.Writes))
	switch {
	case err != nil:
		return fmt.Errorf("a sequence's store %q, what git ignores there: %w: refused, nothing written", p.Key, err)
	case len(ignored) == 0:
		return nil
	}
	oplog.Logf("a sequence refused: git ignores %q", ignored)
	return refusal.RefuseAs(refusal.RefusedConflict, msgSequenceIgnored)
}

// ignoredOf: those of rels, files of the store key there or not, that its
// git takes into no version (gitstore.Ignored), by their names inside it;
// an error where git can't say.
func (st *Store) ignoredOf(key storage.StoreKey, rels []string) ([]string, error) {
	inner := make([]string, len(rels))
	for i, rel := range rels {
		in, ok := router.RelsOf(key).Inner(rel)
		if !ok {
			return nil, fmt.Errorf("%q isn't of the store %q", rel, key)
		}
		inner[i] = in
	}
	return gitstore.Ignored(st.repoOf(key), "a change across stores", inner)
}

// recordPart: p as part-<n>.json records it, each Expect read now and
// held to its stamp; an upload's bytes recorded by their sha256 (sumBody:
// p's write then puts only those bytes).
func (st *Store) recordPart(ctx context.Context, pages Pages, p *seqPart) (partFile, error) {
	_, email := versionAuthor(p.l.User)
	f := partFile{Store: p.Key, User: p.l.User, Email: email, Message: string(p.l.Message), Quiet: p.l.Quiet}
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
	p.l.Writes = slices.Clone(p.l.Writes)
	for j, w := range p.l.Writes {
		pw := partWrite{Rel: w.Rel, From: w.From, Text: w.Text, Durable: w.Durable, MayFail: w.MayFail}
		if w.Body != nil {
			var err error
			if p.l.Writes[j].Body, pw.Upload, err = sumBody(w); err != nil {
				return partFile{}, fmt.Errorf("a sequence's upload %q can't be read: %w: refused, nothing written", w.Rel, err)
			}
		}
		f.Writes = append(f.Writes, pw)
	}
	also, err := st.pathRels(p.l.Message, append(slices.Clip(p.l.Paths), p.l.Also...))
	if err != nil {
		return partFile{}, err
	}
	f.Also = also
	return f, nil
}

// sumBody: the sha256 of the bytes w's Body writes, read once now, and
// a Body that writes them again, failing where they aren't those bytes
// (storage.ErrBodySize: the source changed since), so the bytes put are
// the bytes recorded.
func sumBody(w storage.Write) (func(io.Writer) error, string, error) {
	h := sha256.New()
	if err := w.Body(h); err != nil {
		return nil, "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	return func(to io.Writer) error {
		h := sha256.New()
		if err := w.Body(io.MultiWriter(to, h)); err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != sum {
			return fmt.Errorf("other bytes than were recorded: %w", storage.ErrBodySize)
		}
		return nil
	}, sum, nil
}

// fileNow: a wiki file as sequenceRead reads it: the sha256 of its
// bytes ("" where it isn't there) and its stamp.
type fileNow struct {
	sum string
	at  storage.Stamp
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
			return fileNow{sum: hex.EncodeToString(sum[:]), at: at}, nil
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
	if _, err := io.Copy(h, f); err != nil {
		return fileNow{}, err
	}
	return fileNow{sum: hex.EncodeToString(h.Sum(nil)), at: f.Info().At}, nil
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
// parts at left noted left (never to be landed) in the same write, with
// why where it isn't "".
func (in *sequenceIntent) note(i int, state string, version storage.Version, left []int, why string) error {
	in.f.Parts[i].State, in.f.Parts[i].Version = state, string(version)
	for _, j := range left {
		in.f.Parts[j].State, in.f.Parts[j].Why = partLeft, why
	}
	if err := writeJSONDurable(filepath.Join(in.dir, "intent.json"), in.f); err != nil {
		return fmt.Errorf("a sequence's intent, noting its part in the store %q: %w", in.f.Parts[i].Store, err)
	}
	return nil
}

// drop: the record of a sequence that stopped removed, so that no start goes
// on with it: the parts not in place noted left first, on disk (a removal
// may come back after a power cut), then its folder taken away. Where
// neither can be done, logged: a start may then find it open.
func (in *sequenceIntent) drop() {
	for i := range in.f.Parts {
		if p := &in.f.Parts[i]; !p.placed() {
			p.State, p.Why = partLeft, whyGainFailed
		}
	}
	noteErr := writeJSONDurable(filepath.Join(in.dir, "intent.json"), in.f)
	if err := in.remove(); err != nil {
		oplog.Logf("a sequence %s stopped, its record isn't removed: %v (its parts noted left: %t)", in.f.ID, err, noteErr == nil)
	}
}

// remove: the intent's folder taken away, intent.json first: a reader
// beside it, or a start after a stop in it, finds no intent
// (errNoIntent), never one whose part files are gone. An error where
// intent.json can't be removed, all of it kept, or where only the
// folder can't: the intent is gone then (its error says so), what is
// left none to every reader and the next start's to remove. All of it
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

// placed: whether the part is in place: landed, or written without a
// version.
func (p intentPart) placed() bool { return p.State == partLanded || p.State == partWritten }

// closeSequence: the intent removed where every part is in place
// (placed) and, for a move, its pairing written (pairSequence); kept
// where a part is pending, for the start, or left (refused as changed,
// or a loss behind a gain that didn't land whole: never tried again,
// its reason in Why), for an admin, with no pairing (the move
// didn't complete): the start logs it each time (finishSequence), and
// a loss left is noted in place once its old copies are removed by hand
// (clearLeft), or an admin removes the intent's folder; and
// kept where the pairing or the removal of its intent.json fails (its
// error; one too where only its folder is left: remove).
func (st *Store) closeSequence(in *sequenceIntent) error {
	if slices.ContainsFunc(in.f.Parts, func(p intentPart) bool { return !p.placed() }) {
		return nil
	}
	if err := st.pairSequence(in.f); err != nil {
		return fmt.Errorf("its move's pairing isn't written: %w", err)
	}
	return in.remove()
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
// (finishSequence), the oldest first (at), each that can't be
// logged and left as it is (one line each: errLogged's are logged
// already). Called before anything else lands, under the page writes'
// lock and then the task files' (the caller's: no sequence lands
// meanwhile). An error, nothing finished, where the folder is there
// and can't be listed: never read as "no intent", which would leave a
// loss pending unsaid (the start stops on it).
// Open to main for the export's tests alone.
//
//zone:door main
func (st *Store) FinishSequences(ctx context.Context) error {
	entries, err := st.sequenceEntries()
	if err != nil {
		return fmt.Errorf("the open sequences in %s can't be listed, so none is finished: %w", st.StatePath(sequencesFolder), err)
	}
	for _, e := range slices.SortedStableFunc(entries, func(a, b sequenceEntry) int { return cmp.Compare(a.at(), b.at()) }) {
		if err := st.finishSequence(ctx, e.in.dir); err != nil && !errors.Is(err, errLogged) {
			oplog.Logf("A sequence %s isn't finished and removed: %v", e.id, err)
		}
	}
	return nil
}

// at: when e's intent was made, the order the start finishes them in, so
// a move is finished before one planned on it (overShown); "", so first,
// where it can't be read, its error finishSequence's to say.
func (e sequenceEntry) at() string {
	if e.err != nil {
		return ""
	}
	return e.in.f.At
}

// openLoss: a part of an open sequence (its intent, kept: FinishSequences)
// that takes files away and isn't in place: pending, for the next start,
// or left (refused as changed, taken back in part, or after a failed MayFail write), for an
// admin, until its old copies are removed by hand (clearLeft) or an
// admin removes the intent. Until it is gone, the old copies it names
// (rels) are still in its store, and nothing may take them elsewhere:
// the page would be in two places for good (sequenceWaits, landWaits).
type openLoss struct {
	id   string
	key  storage.StoreKey
	left bool
	why  string // where left, its part's Why
	rels []string
}

// refusal: the refusal, nothing written, of a change that would take
// files of o's elsewhere: a storage.LeftCopyError naming rel, the old
// copy it would take, where o is left, TakenBack where its removal was
// taken back in part, else NotWhole but where that copy was changed (no why
// noted): it may be the only one; storage.ErrSequencePending where the next
// start lands it.
func (o openLoss) refusal(rel string) error {
	if o.left {
		return fmt.Errorf("the store %q, in the open sequence %s: %w: refused, nothing written", o.key, o.id, &storage.LeftCopyError{Rel: rel, NotWhole: o.why != "" && o.why != whyTakenBack, TakenBack: o.why == whyTakenBack})
	}
	return fmt.Errorf("the store %q, in the open sequence %s: %w: refused, nothing written", o.key, o.id, storage.ErrSequencePending)
}

// openLosses: every openLoss of the open sequences, a part's rels the
// writes of its part file that remove (no text, no From, no upload). An
// error wrapping storage.ErrSequenceUnread where the open sequences, an
// intent or a part file of theirs can't be read or isn't as written
// (readSequence: a format not known among them), or a part is of a
// state not known: never read as none. A folder without intent.json is
// none (nothing landed, or ended: errNoIntent). To a page write an open
// sequence is one stopped or kept, as page writes run one at a time (the
// pages' lock); a task's landing holds no such lock, and may meet one
// still landing beside it: refused as one open, or none once it ended.
func (st *Store) openLosses() ([]openLoss, error) {
	entries, err := st.sequenceEntries()
	if err != nil {
		return nil, fmt.Errorf("the open sequences in %s can't be listed: %w: %w, refused, nothing written", st.StatePath(sequencesFolder), err, storage.ErrSequenceUnread)
	}
	var losses []openLoss
	for e := range entries {
		switch {
		case errors.Is(e.err, errNoIntent):
			continue
		case e.err != nil:
			return nil, fmt.Errorf("the open sequence %s can't be read: %w: %w, refused, nothing written", e.id, e.err, storage.ErrSequenceUnread)
		case e.in.space != nil: // no files of its own to lose: spaceWaits holds its keys back
			continue
		}
		for i, p := range e.in.f.Parts {
			switch {
			case p.placed():
				continue
			case p.State != partPending && p.State != partLeft:
				return nil, fmt.Errorf("the open sequence %s has its part %d %q, not known: %w, refused, nothing written", e.id, i+1, p.State, storage.ErrSequenceUnread)
			}
			if o := (openLoss{id: e.in.f.ID, key: p.Store, left: p.State == partLeft, why: p.Why, rels: e.files[i].removals()}); len(o.rels) > 0 {
				losses = append(losses, o)
			}
		}
	}
	return losses, nil
}

// sequenceWaits: a refusal before anything of a sequence is written
// where a store one of its parts takes files from (SequencePart.Loses)
// holds an openLoss pending: what it holds is not yet as it will be, so
// files taken from it now could be the loss's old copies, moved too (a
// page twice); or where any of its writes takes away or moves one of a
// left openLoss's old copies (the hazard is the page landing twice;
// other files of that store go, and an edit of the copy, a link
// re-pointed in it, too). Its refusal (openLoss.refusal), or
// storage.ErrSequenceUnread (openLosses).
func (st *Store) sequenceWaits(parts []seqPart) error {
	var from []storage.StoreKey
	var away []string // every rel a write of the sequence takes away or moves
	for _, p := range parts {
		if p.Loses() {
			from = append(from, p.Key)
		}
		for _, w := range p.l.Writes {
			switch {
			case w.From != "":
				away = append(away, w.From)
			case w.Text == nil && w.Body == nil:
				away = append(away, w.Rel)
			}
		}
	}
	if len(from) == 0 {
		return nil
	}
	losses, err := st.openLosses()
	if err != nil {
		return unreadRefused(err)
	}
	for _, o := range losses {
		switch rel := o.moved(away); {
		case o.left && rel != "":
			return o.refusal(rel)
		case !o.left && slices.Contains(from, o.key):
			return o.refusal("")
		}
	}
	return nil
}

// landWaits: a refusal before anything of l, a landing in one store, is
// written where it moves (From) an old copy an openLoss names, or takes
// one away while putting a file (a rename whose text changes): the page
// would stay in two places once the loss lands or is cleared. A removal
// alone is let through: the start finds the copy gone. Its refusal
// (openLoss.refusal), or storage.ErrSequenceUnread (openLosses); no read
// where l moves and removes nothing.
func (st *Store) landWaits(l Landing) error {
	var away []string
	puts := false // a write that puts or moves a file
	for _, w := range l.Writes {
		switch {
		case w.From != "":
			away, puts = append(away, w.From), true
		case w.Text == nil && w.Body == nil:
			away = append(away, w.Rel)
		default:
			puts = true
		}
	}
	if len(away) == 0 || !puts {
		return nil
	}
	losses, err := st.openLosses()
	if err != nil {
		return unreadRefused(err)
	}
	for _, o := range losses {
		if rel := o.moved(away); rel != "" {
			return o.refusal(rel)
		}
	}
	return nil
}

// moved: the first of o's old copies among away, the rels a landing
// takes away or moves; "" where none is.
func (o openLoss) moved(away []string) string {
	if i := slices.IndexFunc(o.rels, func(rel string) bool { return slices.Contains(away, rel) }); i >= 0 {
		return o.rels[i]
	}
	return ""
}

// errLogged: finishSequence stopped where it logged why already (a gain
// left): FinishSequences logs nothing more.
var errLogged = errors.New("logged")

// finishSequence: the intent in dir finished forward, its folder
// removed once every part is in place; an error, the folder kept with
// what was noted, where it can't be. A folder without intent.json is
// removed (nothing landed, or a stop cut its removal off: errNoIntent).
// Where the wiki's stores have no history
// (Caps.History off) nothing is judged: "can't tell", the intent kept
// as it is, nothing taken away (no part counts as in place without its
// commit looked for). Each part in order, by the first of these that holds:
//   - noted landed or written: passed over; noted left: logged, never
//     landed, a loss noted done once its old copies are gone (clearLeft),
//     but none of moved tasks whose new copies are lost (stillLeft);
//   - its store no longer one of the wiki's: left (leftWhy);
//   - a loss, or what comes before one, or any part of moved tasks, where a
//     file a gain before it put is gone, or, of tasks, its space is closed:
//     left (copiesLost), as another file
//     made there since would else pass for the new copy at a later start;
//     where one can't be read, pending;
//   - part 1 with no part noted: finishFirst, which may find that nothing
//     happened (the folder removed) or that it isn't to land (left);
//   - every file as the part leaves it: noted with its commit, what that
//     lacks, or all without one, taken into one (finishPlaced);
//   - every file as read or as the part leaves it: landed as recorded, its
//     user, message and trailer (replayPart), a loss and what comes before
//     one only where the new space isn't closed, and none over an old copy shown again (overShown), else left;
//   - else left (leave), with the losses after it where it gains.
//
// The walk stops at a gain left, and at a part that can't be read or
// judged or fails to land, which stays pending for the next start; so a
// loss lands only after every gain before it is there. Every part in
// place, the folder is removed after a move's pairing is written
// (closeSequence).
//
// It runs only at the start, so no store goes between its list of the
// stores (keys) and what it reads of them.
func (st *Store) finishSequence(ctx context.Context, dir string) error {
	in, files, err := readSequence(st.Cfg.Data, dir)
	switch {
	case errors.Is(err, errNoIntent):
		return in.remove()
	case err != nil:
		return err
	case in.space != nil: // the spaces' start finishes it
		return nil
	case !st.Cfg.Caps.History:
		return errors.New("the wiki's stores have no history, so what landed can't be told: nothing taken away")
	}
	pages, err := st.openPagesNow()
	if err != nil {
		return err
	}
	keys, err := st.storeKeys()
	if err != nil {
		return err
	}
	for i := range in.f.Parts {
		if removed, err := st.finishPart(ctx, pages, in, i, files, keys); removed || err != nil {
			return err
		}
	}
	return st.closeSequence(in)
}

// finishPart: part i of in (files[i]) finished as finishSequence says,
// keys the wiki's stores; true where the intent's folder was removed
// (stopped before its first part landed: finishFirst), an error where the
// walk stops.
func (st *Store) finishPart(ctx context.Context, pages Pages, in *sequenceIntent, i int, files []partFile, keys []storage.StoreKey) (bool, error) {
	p, f := in.f.Parts[i], files[i]
	if p.State == partLeft {
		return false, st.stillLeft(ctx, pages, in, i, files, keys)
	}
	if judge, err := toJudge(in.f.ID, p, f); !judge {
		return false, err
	}
	why, err := st.copiesLost(ctx, pages, in, files, i) // before anything can stop the walk: a later start may find another file there
	if why = cmp.Or(st.leftWhy(p, f, keys), why); why != "" {
		return false, in.leave(i, files, why)
	}
	if err != nil {
		return false, err
	}
	j, err := judgePart(ctx, pages, f)
	if err != nil {
		return false, fmt.Errorf("its part in the store %q can't be judged: %w", p.Store, err)
	}
	switch {
	case i == 0 && !slices.ContainsFunc(in.f.Parts, func(p intentPart) bool { return p.State != partPending }):
		return st.finishFirst(ctx, pages, in, files, j)
	case j.placed == j.of:
		return false, st.finishPlaced(ctx, pages, in, i, f, j)
	case i == 0 || j.expect == nil:
		return false, in.leave(i, files, j.why)
	}
	if why, err = st.intoClosed(in, files, i); why == "" && err == nil {
		why, err = st.overShown(in, f)
	}
	switch {
	case err != nil:
		return false, err
	case why != "":
		return false, in.leave(i, files, why)
	}
	return false, st.replayPart(ctx, in, i, f, j, "")
}

// finishPlaced: part i of in (its file f), all in place (j): noted with
// its commit (placedVersions), those of its files the commit was made without
// (storage.ErrPutBack; lacking), in place again since, taken into one
// now; with no commit found, all that are uncommitted, as a kill left them.
// An error where the commit, or what it holds, can't be told.
func (st *Store) finishPlaced(ctx context.Context, pages Pages, in *sequenceIntent, i int, f partFile, j judged) error {
	made, moved, err := st.placedVersions(ctx, pages, in, i)
	switch {
	case errors.Is(err, storage.ErrNoVersion): // its history rewritten: no text is put again, only what is uncommitted taken in
		moved = true
	case err != nil:
		return fmt.Errorf("its part in the store %q is in place, its commit can't be told (%w): nothing after it lands", f.Store, err)
	case len(made) > 0:
		v := made[0]
		lacks, err := lacking(ctx, pages, f, made)
		if err != nil {
			return fmt.Errorf("its part in the store %q is in place, what its commit %s holds can't be told (%w): nothing after it lands", f.Store, v, err)
		}
		if len(lacks) == 0 {
			return in.note(i, partLanded, v, nil, "")
		}
		f.Writes, f.Also = nil, lacks // the rest, uncommitted, is a person's since
		return st.replayPart(ctx, in, i, f, j, v)
	}
	if moved { // its Also, never judged by bytes, may hold another's draft since
		f.Also = nil
	}
	return st.replayPart(ctx, in, i, f, j, "")
}

// lacking: the rels f, all in place, writes or takes away that none of its
// commits made holds as they lie; an error where that can't be told. Asked of
// each: an earlier start's own, killed before it was noted, stands on what a
// person committed after the first.
func lacking(ctx context.Context, pages Pages, f partFile, made []storage.Version) ([]string, error) {
	h, err := pages.HistoryOf(f.Store)
	if err != nil {
		return nil, err
	}
	end, lacks := partEnds(f)
	for _, v := range made {
		var still []string
		for _, rel := range lacks {
			held, err := heldAt(ctx, h, v, rel, end[rel].gone)
			if err != nil {
				return nil, err
			}
			if !held {
				still = append(still, rel)
			}
		}
		lacks = still
	}
	return lacks, nil
}

// heldAt: the version v of h has rel as it lies now, gone or a file; an error
// where that can't be told.
func heldAt(ctx context.Context, h storage.History, v storage.Version, rel string, gone bool) (held bool, err error) {
	if gone {
		_, err = h.SizeAt(ctx, v, rel)
	} else {
		held, err = h.SameAt(ctx, v, rel)
	}
	if errors.Is(err, storage.ErrNotExist) {
		return gone, nil
	}
	return held, err
}

// finishFirst: part 1 of in (files[0], judged j), every part pending: a
// stop before it was noted landed. With no commit of it and none of its
// files placed, or an upload of it missing (whose bytes can't be put
// again), nothing happened: the intent's folder is removed (true), the
// files placed logged. It is left, nothing more put nor taken away, where
// what was done by hand since bars it (firstBarred), or where it isn't all
// in place and a file of it is neither as read nor as put, or it was
// committed already or that can't be told. Else it is landed as recorded.
// An error, the intent kept for the next start, where any of this can't be
// told or it doesn't land. The start holds the page writes' and the task
// files' lock and serves no one yet (MakeReady); a file changed by hand
// after the judging fails its expect (replayPart).
func (st *Store) finishFirst(ctx context.Context, pages Pages, in *sequenceIntent, files []partFile, j judged) (bool, error) {
	f, whole := files[0], j.placed == j.of
	made, moved, err := st.placedVersions(ctx, pages, in, 0)
	lost := errors.Is(err, storage.ErrNoVersion) // its history rewritten since
	switch {
	case err != nil && !lost:
		return false, fmt.Errorf("its first part in the store %q has %d of its %d files placed, its commit can't be told: %w", f.Store, j.placed, j.of, err)
	case len(made) == 0 && (j.placed == 0 || j.why != ""):
		oplog.Logf("A sequence %s stopped before its first part landed (%d of its %d files placed in the store %q: %v): nothing taken away", in.f.ID, j.placed, j.of, f.Store, slices.Sorted(maps.Keys(j.done)))
		return true, in.remove()
	}
	why, err := st.firstBarred(ctx, pages, in, files, whole)
	switch {
	case err != nil:
		return false, err
	case why != "" || !whole && (len(made) > 0 || lost || j.expect == nil):
		return false, in.leave(0, files, cmp.Or(why, j.why))
	case whole:
		return false, st.finishPlaced(ctx, pages, in, 0, f, j)
	case moved: // its Also, never judged by bytes, may hold another's draft since
		f.Also = nil
	}
	return false, st.replayPart(ctx, in, 0, f, j, "")
}

// firstBarred: why the first part of in (files[0]) isn't landed whatever
// its own files hold: since the stop the new space was closed (intoClosed),
// not all of it is in place and it would write over an old copy shown again
// (overShown), or a file at an old place changed, where in moves tasks
// (changedSince), or deleted, where not all of the part is in place (whole; goneSince); ""
// where none of these, an error where that can't be told.
func (st *Store) firstBarred(ctx context.Context, pages Pages, in *sequenceIntent, files []partFile, whole bool) (string, error) {
	why, err := st.intoClosed(in, files, 0)
	if why == "" && err == nil && !whole {
		why, err = st.overShown(in, files[0])
	}
	switch {
	case why != "" || err != nil:
		return why, err
	case in.f.Kind == SequenceTasks:
		return changedSince(ctx, pages, asRead(files))
	case whole:
		return "", nil
	}
	return goneSince(ctx, pages, asRead(files))
}

// changedSince: why no first part of moved tasks lands before the parts
// files: a file of one is neither as read nor as that part leaves it. The
// first in place, the old copies there are hidden and the next write of
// their file drops them (taskfiles' superseded), an edit made since with
// them. "" where there is none, an error where one can't be read.
func changedSince(ctx context.Context, pages Pages, files []partFile) (string, error) {
	for _, f := range files {
		switch j, err := judgePart(ctx, pages, f); {
		case err != nil:
			return "", fmt.Errorf("its part in the store %q can't be judged: %w", f.Store, err)
		case j.placed < j.of && j.expect == nil:
			return fmt.Sprintf("a file in the store %q was changed since", f.Store), nil
		}
	}
	return "", nil
}

// goneSince: why no first part lands before the parts files: a file one of
// them read is gone, deleted by hand since, and is not to come back in the
// new space; "" where all are there, an error where one can't be read.
func goneSince(ctx context.Context, pages Pages, files []partFile) (string, error) {
	for _, f := range files {
		for _, e := range f.Expect {
			switch now, err := sequenceRead(ctx, pages, e.Rel); {
			case err != nil:
				return "", fmt.Errorf("its part in the store %q can't be judged: %w", f.Store, err)
			case now.sum == "" && e.SHA256 != "":
				return fmt.Sprintf("a file in the store %q was deleted since", f.Store), nil
			}
		}
	}
	return "", nil
}

// intoClosed: why part i of in (files), which takes files out of one store,
// isn't finished into another (firstBarred, copiesLost, finishPart): that one's space
// is closed or deleted for good (ended, by hand while Zonewiki was stopped:
// Zonewiki's own closing waits for the sequence), where no one would see
// them. Of tasks, whose old files are mostly rewritten, not taken away, the
// spaces of the first part and of those before part i are always asked, and
// the closed ones' parts marked (loseCopy). An archived one takes them. An error
// where its file can't be read whole, or isn't there (storeListed): it is no
// one's then, and may be closed.
func (st *Store) intoClosed(in *sequenceIntent, files []partFile, i int) (string, error) {
	s, closed := st.Settings(), ""
	if i > 0 && in.f.Kind != SequenceTasks && !slices.ContainsFunc(files[i:], partFile.loses) {
		return "", nil // nothing old goes from here on
	}
	for n, f := range files {
		gains := in.f.Kind == SequenceTasks && n <= max(i-1, 0) ||
			slices.ContainsFunc(files, func(l partFile) bool { return l.loses() && l.Store != f.Store })
		if s == nil || f.loses() || !gains {
			continue
		}
		switch why, err := spaceClosed(s, f.Store); {
		case why != "":
			closed = cmp.Or(closed, why)
			in.loseCopy(n, whyCopyClosed)
		case err != nil && closed == "":
			return "", err
		}
	}
	return closed, nil
}

// spaceClosed: that the space of the store key is closed, by its file as s
// has it; "" where it is open, an error where that can't be told.
func spaceClosed(s *Settings, key storage.StoreKey) (string, error) {
	k := keyFolder(key)
	sp := s.Spaces().Space(k.key)
	if k.user != "" {
		sp = s.Spaces().PrivateKept(k.user, k.name)
	}
	listed, err := storeListed(s, k)
	switch {
	case sp != nil && sp.Ended:
		return fmt.Sprintf("the space of the store %q is closed", key), nil
	case sp != nil && sp.Broken != "":
		err = errors.New(sp.Broken)
	case err == nil && !listed:
		err = errors.New("it has no file that can be read")
	}
	if err != nil {
		return "", fmt.Errorf("whether the space of the store %q is closed can't be told: %w", key, err)
	}
	return "", nil
}

// leftWhy: why part p (its file f) is to be left whatever its files
// hold: its store no longer one of keys, or its files no longer all in
// its store (storeFor: a layout changed since); "" where neither.
func (st *Store) leftWhy(p intentPart, f partFile, keys []storage.StoreKey) string {
	if !slices.Contains(keys, p.Store) {
		return "its store no longer the wiki's"
	}
	if key, err := st.storeFor(storage.Landing{Also: f.rels()}); err != nil || key != p.Store {
		return "its files no longer in its store"
	}
	return ""
}

// leave: part i of in (files[i]) noted left, never to be tried again,
// and where it gains, the parts that lose after it with it, in one write
// (as a live gain refused: no loss is pending behind a gain left); its
// line logged with why (logLeft). nil for a loss (the walk goes on),
// errLogged for a gain (nothing after it lands); the note's error where
// it fails.
func (in *sequenceIntent) leave(i int, files []partFile, why string) error {
	var losses []int
	if !files[i].loses() {
		for j := i + 1; j < len(files); j++ {
			if files[j].loses() && in.f.Parts[j].State == partPending {
				losses = append(losses, j)
			}
		}
	}
	in.f.Parts[i].Why = why
	if err := in.note(i, partLeft, "", losses, whyGainFailed); err != nil {
		return err
	}
	return logLeft(in.f.ID, in.f.Parts[i], files[i], why)
}

// clearLeft: part i of in, a loss left (f its file), judged again at
// each start (keys the wiki's stores): noted in place, without a
// version or the reason it was left for, where none of the old copies it takes away is there any more
// (removed by hand since, so the move is complete: the intent then
// closes as closeSequence says), its line logged; else logged left
// again (logLeft), as also where its store is no longer one of keys or
// its files no longer in it (leftWhy: its copies then can't be told
// gone). An error where one can't be read (a store's folder missing
// too): the walk stops.
func (st *Store) clearLeft(ctx context.Context, pages Pages, in *sequenceIntent, i int, f partFile, keys []storage.StoreKey) error {
	p := in.f.Parts[i]
	if st.leftWhy(p, f, keys) != "" {
		return logLeft(in.f.ID, p, f, p.Why)
	}
	switch j, err := judgePart(ctx, pages, f); {
	case err != nil:
		return fmt.Errorf("its part in the store %q, left, can't be judged again: %w", p.Store, err)
	case j.placed < j.of:
		return logLeft(in.f.ID, p, f, p.Why)
	}
	oplog.Logf("A sequence %s has its part in the store %q, left before, cleared: its old copies are gone (%s)", in.f.ID, p.Store, strings.Join(f.removals(), ", "))
	in.f.Parts[i].Why = ""
	return in.note(i, partLanded, "", nil, "")
}

// placedVersions: the versions of part i of in, newest first, looked for
// in its store's commits after the last one the intent knows of (the version noted by the
// latest earlier part in the same store, Before where there is none), up
// to the head: those whose message marks the sequence (Zone-Move or
// Zone-Step: the part's own commit, as nothing of the sequence lands after
// it before the start, and what an earlier start committed of it), others'
// commits after them or not; none where none does (placed without a commit of its own, or taken into one made by hand
// since: replayPart then takes what is uncommitted into a version); moved
// where the head isn't that last commit. An error where the head or the
// commits can't be read, storage.ErrNoVersion where the history no longer
// has the known one: never "not committed", but where a power cut took that
// one (cutTook): the part's own stood on it, and is gone too.
func (st *Store) placedVersions(ctx context.Context, pages Pages, in *sequenceIntent, i int) (made []storage.Version, moved bool, err error) {
	p := in.f.Parts[i]
	known := p.Before
	for _, q := range in.f.Parts[:i] {
		if q.Store == p.Store && q.Version != "" {
			known = q.Version
		}
	}
	h, err := pages.HistoryOf(p.Store)
	if err != nil {
		return nil, false, err
	}
	head, err := h.Head(ctx)
	switch {
	case err != nil:
		return nil, false, err
	case string(head) == known:
		return nil, false, nil
	case head == "":
		return nil, true, fmt.Errorf("no version there, %s known: %w", known, storage.ErrNoVersion)
	}
	err = h.Log(ctx, storage.LogAsk{In: storage.Whole(), After: storage.Version(known), Upto: head}, func(c storage.Change) bool {
		if m := history.CommitMarkOfMessage(c.Message); m.Move == in.f.ID || m.Step == in.f.ID {
			made = append(made, c.ID)
		}
		return true
	})
	switch {
	case errors.Is(err, storage.ErrNoVersion) && st.cutTook(p.Store, string(head), known):
		return nil, true, nil
	case err != nil:
		return nil, true, err
	}
	return made, true, nil
}

// cutTook: whether the commit known, not in the history of the store key,
// was lost in a power cut: its saved note says that Zonewiki's landings made
// it on head (gitstore.MadeSince). Asked of the note, not kept from the
// repair, as that may have been an earlier start's, or none (a history that
// is whole but old). False where the note can't be read.
func (st *Store) cutTook(key storage.StoreKey, head, known string) bool {
	lines, err := gitstore.SavedLines(st.repoOf(key).dir())
	return err == nil && gitstore.MadeSince(lines, head, known)
}

// toJudge: whether part p (its file f) of the sequence id is to be
// judged by its files: pending; false with nil where it is in place as
// noted or a loss left, false with errLogged where it is a gain left
// (each left one logged with the reason it was left for: logLeft), with
// an error where the walk stops (a state not known, a part file of
// another store).
func toJudge(id string, p intentPart, f partFile) (bool, error) {
	switch {
	case p.placed():
		return false, nil
	case p.State != partPending:
		return false, fmt.Errorf("its part in the store %q is %q", p.Store, p.State)
	case f.Store != p.Store:
		return false, fmt.Errorf("its part's file is of the store %q, not %q", f.Store, p.Store)
	}
	return true, nil
}

// logLeft: the line of part p (its file f) of the sequence id left, with
// its store, why (leftWhy's; "": none noted, a file in neither the
// state the part read nor the one it leaves, or, in an intent written
// before reasons were, a write that failed) and its files, each once,
// telling to check both stores before taking anything away (a part left
// may hold the only copy); nil for a loss, errLogged for a gain (nothing
// after it lands).
func logLeft(id string, p intentPart, f partFile, why string) error {
	if why == "" {
		why = "no reason noted: a file not as recorded or a write that failed"
	}
	oplog.Logf("A sequence %s has its part in the store %q left (%s, never tried again), kept for an admin (check both stores before taking anything away): %s", id, p.Store, why, strings.Join(slices.Compact(slices.Sorted(slices.Values(f.rels()))), ", "))
	if f.loses() {
		return nil
	}
	return errLogged
}

// replayPart: f, part i of in, landed now as it was recorded, but for
// the writes whose files j judged done already, with j's expects, and
// noted; the files done taken into its version as they are (Also: a
// kill left them placed, uncommitted; nothing where a commit has them:
// noted then with made, the part's commit found, "" for none).
// An error, nothing noted (still pending, tried at the next start),
// where it fails, is taken back in part or not known to be there for good
// (partInPlace) or one of its writes failed, committed or not.
func (st *Store) replayPart(ctx context.Context, in *sequenceIntent, i int, f partFile, j judged, made storage.Version) error {
	also := slices.Clone(f.Also)
	for _, w := range f.Writes {
		for _, rel := range []string{w.Rel, w.From} {
			if j.done[rel] && !slices.Contains(also, rel) {
				also = append(also, rel)
			}
		}
	}
	l := Landing{User: f.User, Message: commitwords.Subject(f.Message), Quiet: f.Quiet, Expect: j.expect}
	for _, rel := range also {
		l.Also = append(l.Also, filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))) // Landing's Also: paths
	}
	for _, w := range f.Writes {
		switch {
		case j.done[w.Rel] && (w.From == "" || j.done[w.From]):
			continue
		case w.Upload != "": // judgePart leaves such a part: never landed as a removal
			return fmt.Errorf("its part in the store %q holds an upload's bytes, which can't be landed again", f.Store)
		}
		l.Writes = append(l.Writes, storage.Write{Rel: w.Rel, Text: w.Text, From: w.From, Durable: w.Durable, MayFail: w.MayFail})
	}
	d, err := st.landWrites(ctx, l)
	state := partInPlace(err)
	switch {
	case state == "":
		return fmt.Errorf("its part in the store %q didn't land: %w", f.Store, err)
	case len(d.Failed) > 0:
		return fmt.Errorf("its part in the store %q landed without %v, so nothing after it lands", f.Store, d.Failed)
	}
	return in.note(i, state, cmp.Or(d.Version, made), nil, "")
}

// errNoIntent: a sequence's folder has no intent.json: it stopped before
// its intent was written, nothing landed, or it ended and its intent is
// removed (remove), also while it was read (readSequence): nothing is
// left to land or to hold back.
var errNoIntent = errors.New("no intent.json")

// sha256Hex: a sha256 as part files record it.
var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// sequenceEntry: a folder in .zone/sequences: its name, whether a
// sequence of this run was landing it before it was read, and what
// readSequence gave (in never nil, whole only where err is nil).
type sequenceEntry struct {
	id    string
	live  bool
	in    *sequenceIntent
	files []partFile
	err   error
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
			e := sequenceEntry{id: d.Name(), live: st.sequenceLive(d.Name())}
			if e.in, e.files, e.err = readSequence(st.Cfg.Data, filepath.Join(top, e.id)); !yield(e) {
				return
			}
		}
	}, nil
}

// readSequence: the intent in dir (of the wiki in top) and its part
// files; errNoIntent only where intent.json isn't there, or no more
// once a read failed: its sequence ended meanwhile (remove), as a
// reader needn't hold the lock it ends under (a task's write beside a
// page's or a space's move); read once, its kind and its fields from the
// same bytes, so one written or removed meanwhile is whole or none; any other
// error where it or a part file can't be read, isn't as written (a
// field not known, a part with no writes, an upload not marked by its
// sha256: it can't be judged) or is of a format not known: a missing
// part file is no missing intent. A space's intent (its kind
// SequenceSpace) is read whole as one (readSpaceIntent) into in.space,
// with no part files.
func readSequence(top, dir string) (*sequenceIntent, []partFile, error) {
	in, files, err := readSequenceFiles(top, dir)
	if err != nil && !errors.Is(err, errNoIntent) {
		if _, gone := os.Lstat(filepath.Join(dir, "intent.json")); errors.Is(gone, os.ErrNotExist) {
			return in, nil, errNoIntent
		}
	}
	return in, files, err
}

// readSequenceFiles: readSequence's reads, one file after the other; an
// error of a part file not there as any other.
func readSequenceFiles(top, dir string) (*sequenceIntent, []partFile, error) {
	in := &sequenceIntent{top: top, dir: dir}
	b, err := os.ReadFile(filepath.Join(dir, "intent.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return in, nil, errNoIntent
	case err != nil:
		return in, nil, err
	}
	if kind, err := intentKind(b); err == nil && kind == SequenceSpace {
		// a space's has its own fields and no parts: read whole as one
		return in, nil, readSpaceIntent(in, b)
	}
	if err := decodeJSON(b, &in.f); err != nil {
		return in, nil, err
	}
	if in.f.Format != intentFormat || len(in.f.Parts) == 0 {
		return in, nil, fmt.Errorf("an intent of the format %d with %d parts, not known", in.f.Format, len(in.f.Parts))
	}
	files := make([]partFile, len(in.f.Parts))
	for i := range files {
		if files[i], err = readPartFile(dir, i+1); err != nil {
			return in, nil, err
		}
	}
	return in, files, nil
}

// readPartFile: part-<n>.json of the intent in dir, an error where it
// can't be read, has no writes or an upload not marked by its sha256
// alone.
func readPartFile(dir string, n int) (partFile, error) {
	var f partFile
	if err := readJSON(filepath.Join(dir, fmt.Sprintf("part-%d.json", n)), &f); err != nil {
		return f, fmt.Errorf("its part %d: %v", n, err)
	}
	if len(f.Writes) == 0 {
		return f, fmt.Errorf("its part %d has no writes", n)
	}
	for _, w := range f.Writes {
		if w.Upload != "" && (w.Text != nil || w.From != "" || !sha256Hex.MatchString(w.Upload)) {
			return f, fmt.Errorf("its part %d's upload %q isn't marked by its sha256 alone", n, w.Rel)
		}
	}
	return f, nil
}

// readJSON: the file path read into v (decodeJSON); its read's error as
// it is.
func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return decodeJSON(b, v)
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

// rels: every rel f names: its writes', their From, its expects' and
// its Also.
func (f partFile) rels() []string {
	rels := slices.Clone(f.Also)
	for _, w := range f.Writes {
		rels = append(rels, w.Rel)
		if w.From != "" {
			rels = append(rels, w.From)
		}
	}
	for _, e := range f.Expect {
		rels = append(rels, e.Rel)
	}
	return rels
}

// texts: the texts f's writes put, in their order.
func (f partFile) texts() []string {
	var out []string
	for _, w := range f.Writes {
		if w.Text != nil {
			out = append(out, *w.Text)
		}
	}
	return out
}

// loses: f takes files away (as SequencePart.Loses: a part that
// removes never also puts).
func (f partFile) loses() bool { return len(f.removals()) > 0 }

// removals: the rels f's writes take away (no text, no From, no upload).
func (f partFile) removals() []string {
	var rels []string
	for _, w := range f.Writes {
		if w.Text == nil && w.Upload == "" && w.From == "" {
			rels = append(rels, w.Rel)
		}
	}
	return rels
}

// endFile: what a part leaves at a rel: taken away, any file (a move's
// from a file no expect read), or bytes of the sha256 sum.
type endFile struct {
	gone, any bool
	sum       string
}

// holds: n is as e.
func (e endFile) holds(n fileNow) bool {
	switch {
	case e.gone:
		return n.sum == ""
	case n.sum == "":
		return false
	}
	return e.any || n.sum == e.sum
}

// judged: a part as judgePart found its files.
type judged struct {
	placed, of int              // how many of its rels hold what it leaves, of how many
	expect     []storage.Expect // where not all: its expects still to hold, at the stamps read now; nil where a file is in neither state
	done       map[string]bool  // the rels that hold what it leaves already
	why        string           // where expect is nil for a reason of its own (whyUploadLost), that reason
}

// judgePart: how many of f's rels hold what it leaves, of how many
// (each rel's last write, a MayFail one too: a missing upload is no
// gain in place; an upload by the sha256 recorded of its bytes), each
// judged on its own: a part a kill cut off half way has some done
// already. Where not all, the expects of the rels not done, at the
// stamps read now, where every one holds the sha256 recorded (as read);
// nil where one doesn't (changed meanwhile), or a move's one side is
// done and the other not (it can't be landed again), or an upload it
// puts isn't there (its bytes can't be landed again: why says so). An
// error where a file can't be read.
func judgePart(ctx context.Context, pages Pages, f partFile) (judged, error) {
	end, rels := partEnds(f)
	j := judged{of: len(rels), done: map[string]bool{}}
	for _, rel := range rels {
		now, err := sequenceRead(ctx, pages, rel)
		if err != nil {
			return judged{}, err
		}
		if end[rel].holds(now) {
			j.placed++
			j.done[rel] = true
		}
	}
	if j.placed == j.of || slices.ContainsFunc(f.Writes, func(w partWrite) bool { return w.From != "" && j.done[w.Rel] != j.done[w.From] }) {
		return j, nil
	}
	if slices.ContainsFunc(f.Writes, func(w partWrite) bool { return w.Upload != "" && !j.done[w.Rel] }) {
		j.why = whyUploadLost
		return j, nil
	}
	j.expect = []storage.Expect{}
	for _, e := range f.Expect {
		if j.done[e.Rel] {
			continue
		}
		now, err := sequenceRead(ctx, pages, e.Rel)
		switch {
		case err != nil:
			return judged{}, err
		case now.sum != e.SHA256:
			j.expect = nil
			return j, nil
		}
		j.expect = append(j.expect, storage.Expect{Rel: e.Rel, At: now.at})
	}
	return j, nil
}

// partEnds: what f leaves at each rel it writes (each rel's last
// write), and those rels in the order first written.
func partEnds(f partFile) (map[string]endFile, []string) {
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
		case w.Upload != "":
			set(w.Rel, endFile{sum: w.Upload})
		case w.Text != nil:
			sum := sha256.Sum256([]byte(*w.Text))
			set(w.Rel, endFile{sum: hex.EncodeToString(sum[:])})
			if w.From != "" { // a move with a new text: From goes as well
				set(w.From, endFile{gone: true})
			}
		case w.From != "":
			from, ok := end[w.From]
			if !ok {
				from = endFile{any: read[w.From] == "", sum: read[w.From]}
			}
			set(w.Rel, from)
			set(w.From, endFile{gone: true})
		default:
			set(w.Rel, endFile{gone: true})
		}
	}
	return end, rels
}
