// The intent of a space moved to another store key (Share…, Make
// private): its folder is renamed with its .git, which is no set of
// file writes and so no LandSequence. It lives beside the sequences'
// intents, in .zone/sequences/<id>/intent.json of the kind "space",
// with no parts: the two keys, the user, the direction, the space file
// to write (opaque here) and the stage reached. While it is open the
// store refuses whatever would write in either key before it is done:
// a landing in the old key, one in the new before the stage "renamed",
// a store made at either, a sequence across stores naming either
// (spaceWaits, storesMadeFor); one that deletes a space for good
// (spaceerase.go) has one key and holds it, and its half's, back to its
// end; and where an intent in the folder can't
// be read and may be of the kind (it names no part sequence's: {}, null,
// a kind not known), every landing (never read as "none");
// an entry of the folder that is no folder is no sequence, skipped. The start
// of the sequences (FinishSequences) skips it: the spaces' start
// finishes it.

package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// SequenceSpace: the kind of a space's intent.
const SequenceSpace = "space"

// spaceIntentFormat: the format of a space's intent.json written here.
const spaceIntentFormat = 1

// The stages of a space's intent, forward only: nothing of the rename
// known done (redone from disk); the folder, the lists and the spaces'
// files written (the files never judged from their text again: a made
// space's file its members edited since is this move's); the settings
// swapped as well; the space's own commit in the new key made (only the
// links elsewhere left).
const (
	SpaceStageStart   = ""
	SpaceStageFiles   = "files"
	SpaceStageRenamed = "renamed"
	SpaceStageOwn     = "own"
)

// The stages of a deletion for good after SpaceStageStart, forward only:
// the space's folder, its lines and files gone from their places; what
// other places keep of it cleaned (only its bytes and the intent left).
const (
	SpaceStageGone  = "gone"
	SpaceStageClean = "clean"
)

// The directions of a space's intent.
const (
	SpaceShare   = "share"
	SpacePrivate = "private"
	SpaceErase   = "erase" // deleted for good (spaceerase.go): one key, stages of its own
)

// SpaceIntent: a space's intent: its id (its folder's name, set where it
// is written), who asked, when (set where written), the store key the
// space leaves and the one it takes, the direction, the space file to
// write (its caller's JSON, kept as it is) and the stage reached. One
// that deletes a space for good (SpaceErase) has its key in Old, no New
// and no File, and what else it erases in Erase (nil for a move).
type SpaceIntent struct {
	ID        string
	User      string
	At        string
	Old, New  storage.StoreKey
	Direction string
	File      json.RawMessage
	Erase     *SpaceErased
	Stage     string
}

// spaceIntentFile: a space's intent.json.
type spaceIntentFile struct {
	Format    int                 `json:"format"`
	ID        string              `json:"id"`
	Kind      string              `json:"kind"`
	User      string              `json:"user"`
	At        string              `json:"at"`
	Rename    [2]storage.StoreKey `json:"rename"`
	Direction string              `json:"direction"`
	File      json.RawMessage     `json:"file,omitempty"`
	Erase     *SpaceErased        `json:"erase,omitempty"`
	Stage     string              `json:"stage"`
}

// spaceStages: a move's stages in their order; eraseStages: a deletion's.
var (
	spaceStages = []string{SpaceStageStart, SpaceStageFiles, SpaceStageRenamed, SpaceStageOwn}
	eraseStages = []string{SpaceStageStart, SpaceStageGone, SpaceStageClean}
)

// intent: f as a SpaceIntent.
func (f spaceIntentFile) intent() SpaceIntent {
	return SpaceIntent{ID: f.ID, User: f.User, At: f.At, Old: f.Rename[0], New: f.Rename[1], Direction: f.Direction, File: f.File, Erase: f.Erase, Stage: f.Stage}
}

// check: why f can't be a space's intent, nil where it can.
func (f spaceIntentFile) check() error {
	switch {
	case f.Format != spaceIntentFormat:
		return fmt.Errorf("a space's intent of the format %d, not known", f.Format)
	case f.Kind != SequenceSpace:
		return fmt.Errorf("a space's intent of the kind %q", f.Kind)
	case f.ID == "" || f.User == "":
		return errors.New("a space's intent without its id or user")
	case f.Direction == SpaceErase:
		return f.checkErase()
	}
	return f.checkMove()
}

// checkMove: why f can't be a move's intent, nil where it can (its
// format, kind, id and user are checked: check).
func (f spaceIntentFile) checkMove() error {
	switch {
	case f.Erase != nil:
		return fmt.Errorf("a space's intent of the direction %q naming what a deletion erases", f.Direction)
	case !repoKeyOK(string(f.Rename[0])) || !repoKeyOK(string(f.Rename[1])) || f.Rename[0] == f.Rename[1]:
		return fmt.Errorf("a space's intent renaming %q to %q", f.Rename[0], f.Rename[1])
	case f.Direction != SpaceShare && f.Direction != SpacePrivate:
		return fmt.Errorf("a space's intent of the direction %q, not known", f.Direction)
	case slices.Contains(f.Rename[:], mainStore):
		return fmt.Errorf("a space's intent renaming %q to %q: the main space never moves", f.Rename[0], f.Rename[1])
	case privateKey(f.Rename[0]) != (f.Direction == SpaceShare) || privateKey(f.Rename[1]) != (f.Direction == SpacePrivate):
		return fmt.Errorf("a space's intent renaming %q to %q, which isn't the direction %q (share: private to shared; "+
			"private: shared to private)", f.Rename[0], f.Rename[1], f.Direction)
	case len(f.File) == 0:
		return errors.New("a space's intent without its space file")
	case !slices.Contains(spaceStages, f.Stage):
		return fmt.Errorf("a space's intent at the stage %q, not known", f.Stage)
	}
	return nil
}

// privateKey: key is a user's (~/<user>/…), as place reads its owner
// (FolderOwner).
func privateKey(key storage.StoreKey) bool {
	o, _ := place.SpaceStores.FolderOwner(string(key))
	_, user := o.User()
	return user
}

// keys: the store keys f names: the two it renames between, or the one
// it erases, its half's, where it has one, and where its past lies up to
// now, the private space's a half went to: one made there meanwhile
// would lie in that past.
func (f spaceIntentFile) keys() []storage.StoreKey {
	if f.Direction != SpaceErase {
		return f.Rename[:]
	}
	keys := []storage.StoreKey{f.Rename[0]}
	if f.Erase.Half != "" {
		keys = append(keys, f.Erase.Half)
	}
	if p := f.Erase.Past; p != nil && p.Stretches[0].Key != f.Rename[0] {
		keys = append(keys, p.Stretches[0].Key)
	}
	return keys
}

// names: whether f names key (keys).
func (f spaceIntentFile) names(key storage.StoreKey) bool { return slices.Contains(f.keys(), key) }

// holdsBack: whether f, open, refuses a landing in key (across: one that
// lies in more than one store): a move the key it leaves, and the one it
// takes before the stage "renamed" or across stores; a deletion for good
// each key it names, at every stage.
func (f spaceIntentFile) holdsBack(key storage.StoreKey, across bool) bool {
	if f.Direction == SpaceErase {
		return f.names(key)
	}
	return key == f.Rename[0] || key == f.Rename[1] && (across || f.Stage == SpaceStageStart || f.Stage == SpaceStageFiles)
}

// intentKind: the kind an intent.json's bytes b say, read loosely (no
// field refused), so that a space's intent is told from a part
// sequence's where it can't be read whole.
func intentKind(b []byte) (string, error) {
	var k struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(b, &k); err != nil {
		return "", err
	}
	return k.Kind, nil
}

// readSpaceIntent: b, in.dir's intent.json, read whole as a space's
// (readSequence, which found its kind): an error where a field isn't
// known, one is missing or its id isn't its folder's name.
func readSpaceIntent(in *sequenceIntent, b []byte) error {
	var f spaceIntentFile
	if err := decodeJSON(b, &f); err != nil {
		return err
	}
	if err := f.check(); err != nil {
		return err
	}
	if f.ID != filepath.Base(in.dir) {
		return fmt.Errorf("a space's intent of the id %q in the folder %q", f.ID, filepath.Base(in.dir))
	}
	in.space = &f
	return nil
}

// partsIntentSaid: whether intent.json in dir, which can't be read whole,
// still says a part sequence's kind (sequenceTrailerKey's four): false,
// as it may be a space's, where it says that one, one not known or none
// ({}, null), or can't be read.
func partsIntentSaid(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "intent.json"))
	if err != nil {
		return false
	}
	kind, err := intentKind(b)
	if err != nil {
		return false
	}
	_, err = sequenceTrailerKey(kind)
	return err == nil
}

// openSpaceIntents: the space intents open in .zone/sequences; an
// error wrapping storage.ErrSequenceUnread where the folder is there
// and can't be listed, or an intent in it can't be read and doesn't say
// it is a part sequence's (partsIntentSaid): never read as none. One
// that says so is openLosses' to refuse.
func (st *Store) openSpaceIntents() ([]spaceIntentFile, error) {
	top := st.StatePath(sequencesFolder)
	es, err := os.ReadDir(top)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("the open sequences in %s can't be listed: %w: %w, refused, nothing written", top, err, storage.ErrSequenceUnread)
	}
	var open []spaceIntentFile
	for _, e := range es {
		if st.sequenceEntryStray(top, e) {
			continue
		}
		dir := filepath.Join(top, e.Name())
		in, _, err := readSequence(st.Cfg.Data, dir)
		switch {
		case errors.Is(err, errNoIntent):
			continue
		case err == nil && in.space != nil:
			open = append(open, *in.space)
			continue
		case err == nil:
			continue
		}
		if !partsIntentSaid(dir) {
			return nil, fmt.Errorf("the open sequence %s can't be read: %w: %w, refused, nothing written", e.Name(), err, storage.ErrSequenceUnread)
		}
	}
	return open, nil
}

// SpaceUnderway: a space's move or deletion for good is open and holds
// what is on disk halfway: a move before the stage "renamed" (its folder,
// files and settings not all there yet), a deletion at every stage. What
// a copy of the whole wiki (an export) asks, which would hold part of the
// space or one being erased. An error where it can't be told
// (openSpaceIntents), never read as none.
func (st *Store) SpaceUnderway() (bool, error) {
	open, err := st.openSpaceIntents()
	return slices.ContainsFunc(open, func(f spaceIntentFile) bool {
		return f.Direction == SpaceErase || f.Stage == SpaceStageStart || f.Stage == SpaceStageFiles
	}), err
}

// sequenceEntryStray: e, an entry of the sequences' folder top, is no
// folder and so no sequence (an editor's backup, a .DS_Store), to be
// skipped by every reader of the folder; said in the log once since the
// start or the last reload (strays), not at every landing.
func (st *Store) sequenceEntryStray(top string, e os.DirEntry) bool {
	if e.IsDir() {
		return false
	}
	st.strays.Lock()
	said := st.strays.said[e.Name()]
	if !said {
		if st.strays.said == nil {
			st.strays.said = map[string]bool{}
		}
		st.strays.said[e.Name()] = true
	}
	st.strays.Unlock()
	if !said {
		oplog.Logf("the sequences' folder %s: %s is no folder, so no sequence: skipped", top, e.Name())
	}
	return true
}

// straysForgotten: every stray entry of the sequences' folder said
// again when next met (a reload).
func (st *Store) straysForgotten() {
	st.strays.Lock()
	st.strays.said = nil
	st.strays.Unlock()
}

// spaceWaits: a refusal, nothing written, of l where a store it lies
// in (its writes', moves', expects', Paths' and Also's rels) is one an
// open space intent leaves, or takes before the stage "renamed"; where
// they lie in more than one store (a sequence across stores, which
// LandSequence cuts), takes at any stage, or names at any stage where it
// deletes a space for good (holdsBack): storage.ErrSpaceMoving, as
// for a rel that can't be placed in a store while an intent is open
// (never skipped). storage.ErrSequenceUnread where the intents can't
// be read (openSpaceIntents).
func (st *Store) spaceWaits(l Landing) error {
	open, err := st.openSpaceIntents()
	if err != nil || len(open) == 0 {
		return err
	}
	also, err := st.pathRels(l.Message, append(slices.Clip(l.Paths), l.Also...))
	if err != nil {
		return pagefiles.SpaceMoving(fmt.Errorf("%w, while a space's move or deletion is open: %w: refused, nothing written", err, untoldBy(open)))
	}
	keys, across, err := st.spacesOf(landingRels(storage.Landing{Writes: l.Writes, Expect: l.Expect, Also: also}))
	if err != nil {
		return pagefiles.SpaceMoving(fmt.Errorf("commit %q: %w, while a space's move or deletion is open: %w: refused, nothing written", l.Message, err, untoldBy(open)))
	}
	for _, key := range keys {
		for _, f := range open {
			if f.holdsBack(key, across) {
				return spaceRefusal(f, key)
			}
		}
	}
	return nil
}

// untoldBy: what refuses a landing that names a place in no store while
// open are: a move to wait for, or, where each is a deletion for good,
// that (storage.ErrSpaceErasing).
func untoldBy(open []spaceIntentFile) error {
	if slices.ContainsFunc(open, func(f spaceIntentFile) bool { return f.Direction != SpaceErase }) {
		return storage.ErrSpaceMoving
	}
	return storage.ErrSpaceErasing
}

// spacesOf: the store keys of the spaces rels lie in, each once, as an
// intent names them: asked of the paths (place.StoreOf), as a store that
// keeps the wiki whole has one key for them all; across: they lie in
// more than one store (Store.StoreOf), never so there, where one version
// takes them all. An error for a rel in no space or no store.
func (st *Store) spacesOf(rels []string) (keys []storage.StoreKey, across bool, err error) {
	var stores []storage.StoreKey
	for _, rel := range rels {
		space, _, ok := place.StoreOf(st.Layout(), rel)
		in, _, kept := st.StoreOf(rel)
		if !ok || !kept {
			return nil, false, fmt.Errorf("%s lies in no store", rel)
		}
		if key := storage.StoreKey(space); !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
		if !slices.Contains(stores, in) {
			stores = append(stores, in)
		}
	}
	return keys, len(stores) > 1, nil
}

// spaceRefusal: the refusal of a write in key while f is open, said to
// its writer as pagefiles.SpaceMoving says it: a deletion for good as
// that (storage.ErrSpaceErasing), never as a move to wait for.
func spaceRefusal(f spaceIntentFile, key storage.StoreKey) error {
	if f.Direction == SpaceErase {
		return pagefiles.SpaceMoving(fmt.Errorf("the store %q, in the open deletion %s of the space %s: %w: refused, nothing written", key, f.ID, f.Rename[0], storage.ErrSpaceErasing))
	}
	return pagefiles.SpaceMoving(fmt.Errorf("the store %q, in the open move of a space %s (%s to %s): %w: refused, nothing written", key, f.ID, f.Rename[0], f.Rename[1], storage.ErrSpaceMoving))
}

// spaceNamed: a refusal where an open space intent names one of keys
// (a store about to be made there would be made over the move);
// storage.ErrSequenceUnread where they can't be read.
func (st *Store) spaceNamed(keys []storage.StoreKey) error {
	open, err := st.openSpaceIntents()
	if err != nil {
		return err
	}
	for _, f := range open {
		for _, key := range keys {
			if f.names(key) {
				return spaceRefusal(f, key)
			}
		}
	}
	return nil
}

// SequencesNaming: a refusal where an intent in .zone/sequences, in any
// state and of any kind, names one of keys: a part in that store, or a
// space's rename from or to it or its deletion (storage.ErrSpaceMoving for a space's,
// storage.ErrSequencePending for a part sequence's); one wrapping
// storage.ErrSequenceUnread where the folder or an intent in it can't
// be read. Nil where none does. A space's move asks it before it
// writes its intent.
func (st *Store) SequencesNaming(keys ...storage.StoreKey) error {
	top := st.StatePath(sequencesFolder)
	es, err := os.ReadDir(top)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("the open sequences in %s can't be listed: %w: %w, refused", top, err, storage.ErrSequenceUnread)
	}
	for _, e := range es {
		if st.sequenceEntryStray(top, e) {
			continue
		}
		in, _, err := readSequence(st.Cfg.Data, filepath.Join(top, e.Name()))
		switch {
		case errors.Is(err, errNoIntent):
			continue
		case err != nil:
			return fmt.Errorf("the open sequence %s can't be read: %w: %w, refused", e.Name(), err, storage.ErrSequenceUnread)
		case in.space != nil:
			if i := slices.IndexFunc(keys, in.space.names); i >= 0 {
				return spaceRefusal(*in.space, keys[i])
			}
			continue
		}
		for _, p := range in.f.Parts {
			if slices.Contains(keys, p.Store) {
				return fmt.Errorf("the store %q, in the open sequence %s: %w: refused", p.Store, in.f.ID, storage.ErrSequencePending)
			}
		}
	}
	return nil
}

// eraseJudged: the deletion f, not written yet, asked whether this store
// can erase its space: on git spaceErasable; in a store that keeps the
// wiki whole its past, set in f for every run (spaceErasure), no open
// intent naming where it lies.
func (st *Store) eraseJudged(f *spaceIntentFile) error {
	if openStore == nil {
		return st.spaceErasable(f.Rename[0])
	}
	past, err := st.spaceErasure(f.Rename[0], f.Erase.Half)
	if err != nil {
		return err
	}
	e := *f.Erase
	e.Past = past
	f.Erase = &e
	return st.SequencesNaming(f.keys()...)
}

// WriteSpaceIntent: si written as a new space's intent at the stage
// SpaceStageStart (its id and time set here, both returned in it), its
// folder made (0700) and synced, intent.json written durably; refused,
// nothing written, where si isn't whole or an intent already names
// a key it names (SequencesNaming), or where a space to be deleted for
// good isn't one this store can erase (eraseJudged, which sets its past). The caller holds
// the locks of the move.
func (st *Store) WriteSpaceIntent(si SpaceIntent) (SpaceIntent, error) {
	f := spaceIntentFile{Format: spaceIntentFormat, ID: newSequenceID(), Kind: SequenceSpace, User: si.User,
		At: st.Now().UTC().Format(time.RFC3339), Rename: [2]storage.StoreKey{si.Old, si.New}, Direction: si.Direction, File: si.File, Erase: si.Erase}
	if si.Stage != SpaceStageStart || si.Direction != SpaceErase && !json.Valid(si.File) {
		return SpaceIntent{}, errors.New("a space's intent not at its start or with its space file not JSON: refused, nothing written")
	}
	if err := f.check(); err != nil {
		return SpaceIntent{}, fmt.Errorf("%w: refused, nothing written", err)
	}
	if err := st.SequencesNaming(f.keys()...); err != nil {
		return SpaceIntent{}, err
	}
	if f.Direction == SpaceErase {
		if err := st.eraseJudged(&f); err != nil {
			return SpaceIntent{}, err
		}
	}
	in := &sequenceIntent{top: st.Cfg.Data, dir: filepath.Join(st.StatePath(sequencesFolder), f.ID)}
	if err := os.MkdirAll(filepath.Dir(in.dir), 0o700); err != nil {
		return SpaceIntent{}, err
	}
	if err := os.Mkdir(in.dir, 0o700); err != nil { // never into another's folder, which a failure below would remove
		return SpaceIntent{}, err
	}
	err := atomicfile.SyncDirs(in.top, in.dir)
	if err == nil {
		err = writeJSONDurable(filepath.Join(in.dir, "intent.json"), f)
	}
	if err != nil {
		return SpaceIntent{}, errors.Join(fmt.Errorf("a space's intent: %w", err), in.remove())
	}
	return f.intent(), nil
}

// readSpaceIntentID: the space's intent id read whole; an error where
// it isn't there, can't be read or isn't a space's.
func (st *Store) readSpaceIntentID(id string) (*sequenceIntent, error) {
	if id == "" || filepath.Base(id) != id {
		return nil, fmt.Errorf("the space's intent %q isn't an open one", id)
	}
	in, _, err := readSequence(st.Cfg.Data, filepath.Join(st.StatePath(sequencesFolder), id))
	switch {
	case err != nil:
		return nil, fmt.Errorf("the space's intent %s can't be read: %w", id, err)
	case in.space == nil:
		return nil, fmt.Errorf("the intent %s isn't a space's", id)
	}
	return in, nil
}

// SpaceIntentNow: the space's intent id as it is now on disk.
func (st *Store) SpaceIntentNow(id string) (SpaceIntent, error) {
	in, err := st.readSpaceIntentID(id)
	if err != nil {
		return SpaceIntent{}, err
	}
	return in.space.intent(), nil
}

// StageSpaceIntent: the space's intent id noted at stage, durably;
// nothing written where it is there already, refused where stage isn't
// the one noted or the next (forward only, one at a time) or not known,
// or the intent can't be read; a deletion's also while something is at
// its key (eraseKeyFree).
func (st *Store) StageSpaceIntent(id, stage string) error {
	in, err := st.readSpaceIntentID(id)
	if err != nil {
		return err
	}
	stages := spaceStages
	if in.space.Direction == SpaceErase {
		stages = eraseStages
	}
	at, to := slices.Index(stages, in.space.Stage), slices.Index(stages, stage)
	switch {
	case to < 0 || to != at && to != at+1:
		return fmt.Errorf("the space's intent %s at the stage %q can't go to %q", id, in.space.Stage, stage)
	case to == at:
		return nil
	}
	in.space.Stage = stage
	if in.space.Direction == SpaceErase { // judged at the new stage: past the start nothing may be at the key
		if err := st.eraseKeyFree(in); err != nil {
			return err
		}
	}
	return writeJSONDurable(filepath.Join(in.dir, "intent.json"), *in.space)
}

// RefileSpaceIntent: the space file of the space's intent id, at its
// start, written anew as file, durably; refused where it is past its
// start (its files are written: they are the spaces' own then), file is
// no JSON or the intent can't be read. The caller holds the settings
// lock, which every move holds until it is past its start.
func (st *Store) RefileSpaceIntent(id string, file json.RawMessage) error {
	in, err := st.readSpaceIntentID(id)
	switch {
	case err != nil:
		return err
	case in.space.Direction == SpaceErase:
		return fmt.Errorf("the space's intent %s deletes the space for good: it has no space file", id)
	case in.space.Stage != SpaceStageStart:
		return fmt.Errorf("the space's intent %s is at the stage %q: its space file is kept", id, in.space.Stage)
	case !json.Valid(file):
		return fmt.Errorf("the space's intent %s: its new space file is no JSON, kept as it was", id)
	}
	in.space.File = file
	return writeJSONDurable(filepath.Join(in.dir, "intent.json"), *in.space)
}

// RemoveSpaceIntent: the space's intent id removed, once its move is
// done; refused where it can't be read whole (never an intent whose
// state isn't known) or isn't at the stage SpaceStageOwn; a deletion's
// at SpaceStageClean, its bytes deleted and nothing at its key, and
// synced, as one that came back in a power cut would hold a new space of
// the name; an error of that sync is one after the removal.
func (st *Store) RemoveSpaceIntent(id string) error {
	in, err := st.readSpaceIntentID(id)
	if err != nil {
		return err
	}
	last := SpaceStageOwn
	if in.space.Direction == SpaceErase {
		last = SpaceStageClean
		if err := st.eraseKeyFree(in); err != nil {
			return err
		}
	}
	if in.space.Stage != last {
		return fmt.Errorf("the space's intent %s is at the stage %q: kept", id, in.space.Stage)
	}
	if err := in.remove(); err != nil || in.space.Direction != SpaceErase {
		return err
	}
	return atomicfile.SyncDirs(st.Cfg.Data, in.dir)
}

// OpenSpaceIntents: the space intents open now, oldest first, for the
// start to finish (the spaces' FinishSpaceMove); an error wrapping
// storage.ErrSequenceUnread where one may be a space's and can't be
// read, never read as none (openSpaceIntents).
func (st *Store) OpenSpaceIntents() ([]SpaceIntent, error) {
	open, err := st.openSpaceIntents()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(open, func(a, b spaceIntentFile) int {
		return cmp.Or(strings.Compare(a.At, b.At), strings.Compare(a.ID, b.ID))
	})
	var out []SpaceIntent
	for _, f := range open {
		out = append(out, f.intent())
	}
	return out, nil
}
