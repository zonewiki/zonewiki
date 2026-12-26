// The intent of a space deleted for good (spaceerase.go): its folder is
// renamed with its .git, which is no set of file writes and so no
// LandSequence. It lives beside the sequences' intents, in
// .zone/sequences/<id>/intent.json of the kind "space", with no parts: the
// space's key, the user, the direction ("erase", the one there is), what
// it erases and the stage reached. While it is open the store refuses
// whatever would write in the space, to its end: a landing there, a store
// made there, a sequence across stores naming it (spaceWaits,
// mayMake); and where an intent in the folder can't be read and may
// be of the kind (it names no part sequence's: {}, null, a kind not known;
// a direction or a format not known, as the "share" and "private" of an
// older version that moved a space to another key, or its "erase", which
// named two), every landing (never read as "none"); an entry of the folder
// that is no folder, nor a link to one, is no sequence, skipped. The start of the sequences (FinishSequences) skips it
// and the spaces' start says it (the spaces' FinishSpaceMove): both keep it.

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
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// SequenceSpace: the kind of a space's intent.
const SequenceSpace = "space"

// spaceIntentFormat: the format of a space's intent.json written here
// (1 kept the key as a pair, the old and the new, and may have named a
// second space, its half: refused as not known).
const spaceIntentFormat = 2

// The stages of a space's intent, forward only: nothing of the deletion
// known done (redone from disk); the space's folder, its lines and files
// gone from their places; what other places keep of it cleaned (only its
// bytes and the intent left).
const (
	SpaceStageStart = ""
	SpaceStageGone  = "gone"
	SpaceStageClean = "clean"
)

// SpaceErase: the one direction of a space's intent: deleted for good
// (spaceerase.go).
const SpaceErase = "erase"

// SpaceIntent: a space's intent: its id (its folder's name, set where it
// is written), who asked, when (set where written), the store key of the
// space (Key), the direction, what else it erases and the stage reached.
// For the wiki's layers alone: a door that wrote or staged one itself would
// delete a space past the operation's checks.
type SpaceIntent struct {
	ID        string
	User      string
	At        string
	Key       storage.StoreKey
	Direction string
	Erase     *SpaceErased
	Stage     string
}

// spaceIntentFile: a space's intent.json.
type spaceIntentFile struct {
	Format    int              `json:"format"`
	ID        string           `json:"id"`
	Kind      string           `json:"kind"`
	User      string           `json:"user"`
	At        string           `json:"at"`
	Key       storage.StoreKey `json:"key"`
	Direction string           `json:"direction"`
	Erase     *SpaceErased     `json:"erase,omitempty"`
	Stage     string           `json:"stage"`
}

// eraseStages: the stages in their order.
var eraseStages = []string{SpaceStageStart, SpaceStageGone, SpaceStageClean}

// intent: f as a SpaceIntent.
func (f spaceIntentFile) intent() SpaceIntent {
	return SpaceIntent{ID: f.ID, User: f.User, At: f.At, Key: f.Key, Direction: f.Direction, Erase: f.Erase, Stage: f.Stage}
}

// check: why f can't be a space's intent, nil where it can.
func (f spaceIntentFile) check() error {
	switch {
	case f.Kind != SequenceSpace:
		return fmt.Errorf("a space's intent of the kind %q", f.Kind)
	case f.ID == "" || f.User == "":
		return errors.New("a space's intent without its id or user")
	}
	if err := intentKnown(f.Direction, f.Format); err != nil {
		return err
	}
	return f.checkErase()
}

// intentKnown: the error of a space's intent of the direction d and the
// format format where this version writes no such one, as the log says it:
// "share" and "private", and any of the format 1, are an older version's,
// which this one can't finish. One without a direction or a format is only
// damaged.
func intentKnown(d string, format int) error {
	const older = "an older version of Zonewiki began it and this version can't finish it, so an admin must look at it"
	switch {
	case d == "" || format == 0:
		return errors.New("a space's intent without its direction or its format")
	case d != SpaceErase:
		return fmt.Errorf("a space's intent of the direction %q, not known: "+older, d)
	case format < spaceIntentFormat:
		return fmt.Errorf("a space's intent of the format %d: "+older, format)
	case format > spaceIntentFormat:
		return fmt.Errorf("a space's intent of the format %d, not known: a newer version of Zonewiki began it", format)
	}
	return nil
}

// names: whether f is of the space key and so, open, holds back what
// writes there, at every stage.
func (f spaceIntentFile) names(key storage.StoreKey) bool { return key == f.Key }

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
// known, one check asks for is missing or its id isn't its folder's name.
// A missing head, owner, stage, lists or archives reads as none given: who
// needs one asks (eraseSpaceRows its head). The direction
// and the format are asked first, as one not known may come with fields of
// its own.
func readSpaceIntent(in *sequenceIntent, b []byte) error {
	var d struct {
		Direction string `json:"direction"`
		Format    int    `json:"format"`
	}
	if err := json.Unmarshal(b, &d); err == nil {
		if err := intentKnown(d.Direction, d.Format); err != nil {
			return err
		}
	}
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
// it is a part sequence's (partsIntentSaid): never read as none, the
// others handed out beside it. One
// that says so is openLosses' to refuse.
func (st *Store) openSpaceIntents() ([]spaceIntentFile, error) {
	entries, err := st.sequenceEntries()
	if err != nil {
		return nil, fmt.Errorf("the open sequences in %s can't be listed: %w: %w, refused, nothing written", st.StatePath(sequencesFolder), err, storage.ErrSequenceUnread)
	}
	var open []spaceIntentFile
	var unread error
	for e := range entries {
		switch {
		case e.err == nil && e.in.space != nil:
			open = append(open, *e.in.space)
		case e.err != nil && !errors.Is(e.err, errNoIntent) && !partsIntentSaid(e.in.dir):
			unread = cmp.Or(unread, fmt.Errorf("the open sequence %s can't be read: %w: %w, refused, nothing written", e.id, e.err, storage.ErrSequenceUnread))
		}
	}
	return open, unread
}

// goingSpaces: the places of the spaces whose deletion for good is open, at
// any stage, by their intents' ids (OpenSpaceIntents), for the settings to
// carry (WithSpacesOf). Where an intent can't be read no other place goes
// for it, which the log says once per cause; one that was (its place known,
// its intent.json still there, or not to be told) goes on going.
func (st *Store) goingSpaces(was map[place.Place]string) map[place.Place]string {
	going := map[place.Place]string{}
	open, err := st.OpenSpaceIntents()
	if err != nil {
		st.goingSaid.Failed(sequencesFolder, "", fmt.Sprintf("which spaces are being deleted for good can't all be told: "+
			"a user added again by hand in %s would see one of theirs that is, until this is mended: %s/%s: %v", people.ConfigName(), people.StateDirName, sequencesFolder, err))
		for p, id := range was {
			if _, gone := os.Lstat(filepath.Join(st.StatePath(sequencesFolder), id, "intent.json")); !errors.Is(gone, os.ErrNotExist) {
				going[p] = id
			}
		}
	} else {
		st.goingSaid.Answered(sequencesFolder, "")
	}
	for _, si := range open {
		if p, ok := place.SpaceAt(string(si.Key)); ok {
			going[p] = si.ID
		}
	}
	return going
}

// SpaceUnderway: a space's deletion for good is open, at any stage, and
// holds what is on disk halfway. What a copy of the whole wiki (an export)
// asks, which would hold part of a space being erased. An error where it
// can't be told (openSpaceIntents), never read as none.
//
//zone:door main
func (st *Store) SpaceUnderway() (bool, error) {
	open, err := st.openSpaceIntents()
	return len(open) > 0, err
}

// sayStray: the entry name of the sequences' folder top, no folder and so
// no sequence (an editor's backup, a .DS_Store, a link that leads to none), said in the log to be
// skipped, once since the start or the last reload (strays), not at every
// landing.
func (st *Store) sayStray(top, name string) {
	st.strays.Lock()
	said := st.strays.said[name]
	if !said {
		if st.strays.said == nil {
			st.strays.said = map[string]bool{}
		}
		st.strays.said[name] = true
	}
	st.strays.Unlock()
	if !said {
		oplog.Logf("the sequences' folder %s: %s is no folder, so no sequence: skipped", top, name)
	}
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
// open space intent names, at any stage: storage.ErrSpaceErasing, as for
// a rel that can't be placed in a store while an intent is open (never
// skipped). storage.ErrSequenceUnread where the intents can't be read
// (openSpaceIntents), in words (unreadRefused).
func (st *Store) spaceWaits(l Landing) error {
	open, err := st.openSpaceIntents()
	if err != nil || len(open) == 0 {
		return unreadRefused(err)
	}
	also, err := st.pathRels(l.Message, append(slices.Clip(l.Paths), l.Also...))
	if err != nil {
		return pagefiles.SpaceErasing(fmt.Errorf("%w, while a space's deletion is open: %w: refused, nothing written", err, storage.ErrSpaceErasing))
	}
	keys, err := st.spacesOf(landingRels(storage.Landing{Writes: l.Writes, Expect: l.Expect, Also: also}))
	if err != nil {
		return pagefiles.SpaceErasing(fmt.Errorf("commit %q: %w, while a space's deletion is open: %w: refused, nothing written", l.Message, err, storage.ErrSpaceErasing))
	}
	return refusalNaming(open, keys)
}

// unreadRefused: err, of a write refused as the open sequences can't be
// read, as its writer is told it (pagefiles.SequenceUnread: neither the
// intent nor why); the log says both.
func unreadRefused(err error) error {
	if errors.Is(err, storage.ErrSequenceUnread) {
		oplog.Logf("a write refused: %v", err)
	}
	return pagefiles.SequenceUnread(err)
}

// refusalNaming: spaceRefusal of the first of keys one of open names, nil
// where none does.
func refusalNaming(open []spaceIntentFile, keys []storage.StoreKey) error {
	for _, key := range keys {
		for _, f := range open {
			if f.names(key) {
				return spaceRefusal(f, key)
			}
		}
	}
	return nil
}

// spacesOf: the store keys of the spaces rels lie in, each once, as an
// intent names them: asked of the paths (place.StoreOf), as a store that
// keeps the wiki whole has one key for them all. An error for a rel in no
// space or no store.
func (st *Store) spacesOf(rels []string) (keys []storage.StoreKey, err error) {
	for _, rel := range rels {
		space, _, ok := place.StoreOf(rel)
		if _, _, kept := st.StoreOf(rel); !ok || !kept {
			return nil, fmt.Errorf("%s lies in no store", rel)
		}
		if key := storage.StoreKey(space); !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

// spaceRefusal: the refusal of a write in key while f is open, said to
// its writer as pagefiles.SpaceErasing says it (storage.ErrSpaceErasing).
func spaceRefusal(f spaceIntentFile, key storage.StoreKey) error {
	return pagefiles.SpaceErasing(fmt.Errorf("the store %q, in the open deletion %s of the space %s: %w: refused, nothing written", key, f.ID, f.Key, storage.ErrSpaceErasing))
}

// spaceNamed: a refusal where an open space intent names one of keys
// (a store about to be made there would be made over the deletion);
// storage.ErrSequenceUnread where they can't be read (unreadRefused).
func (st *Store) spaceNamed(keys []storage.StoreKey) error {
	open, err := st.openSpaceIntents()
	if err != nil {
		return unreadRefused(err)
	}
	return refusalNaming(open, keys)
}

// SequencesNaming: a refusal where an intent in .zone/sequences, in any
// state and of any kind, names one of keys: a part in that store
// (storage.ErrSequencePending), or a space's deletion
// (storage.ErrSpaceErasing); one wrapping storage.ErrSequenceUnread where
// the folder or an intent in it can't be read. Nil where none does.
// WriteSpaceIntent asks it before it writes its own.
func (st *Store) SequencesNaming(keys ...storage.StoreKey) error {
	entries, err := st.sequenceEntries()
	if err != nil {
		return fmt.Errorf("the open sequences in %s can't be listed: %w: %w, refused", st.StatePath(sequencesFolder), err, storage.ErrSequenceUnread)
	}
	for e := range entries {
		switch {
		case errors.Is(e.err, errNoIntent):
			continue
		case e.err != nil:
			return fmt.Errorf("the open sequence %s can't be read: %w: %w, refused", e.id, e.err, storage.ErrSequenceUnread)
		case e.in.space != nil:
			if i := slices.IndexFunc(keys, e.in.space.names); i >= 0 {
				return spaceRefusal(*e.in.space, keys[i])
			}
			continue
		}
		for _, p := range e.in.f.Parts {
			if slices.Contains(keys, p.Store) {
				return fmt.Errorf("the store %q, in the open sequence %s: %w: refused", p.Store, e.in.f.ID, storage.ErrSequencePending)
			}
		}
	}
	return nil
}

// eraseJudged: the deletion f, not written yet, asked whether this store
// can erase its space: on git spaceErasable; in a store that keeps the
// wiki whole the version it begins at is set in f, for every run
// (eraseHead).
func (st *Store) eraseJudged(f *spaceIntentFile) error {
	if openStore == nil {
		return st.spaceErasable(f.Key)
	}
	head, err := st.eraseHead(f.Key)
	if err != nil {
		return err
	}
	e := *f.Erase
	e.Head = &head
	f.Erase = &e
	return nil
}

// WriteSpaceIntent: si written as a new space's intent at the stage
// SpaceStageStart (its id and time set here, both returned in it), its
// folder made (0700), intent.json written durably; refused,
// nothing written, where si isn't whole, an intent already names its key
// (SequencesNaming), or this store can't erase the space (eraseJudged,
// which sets the version it begins at). Where its folder can't be synced
// the intent is taken away again, durably; ErrEraseBackUnsynced with the intent where
// that fails too, as the next start may find it. The caller holds the deletion's
// locks (spaceerase.go).
func (st *Store) WriteSpaceIntent(si SpaceIntent) (SpaceIntent, error) {
	f := spaceIntentFile{Format: spaceIntentFormat, ID: newSequenceID(), Kind: SequenceSpace, User: si.User,
		At: st.Now().UTC().Format(time.RFC3339), Key: si.Key, Direction: si.Direction, Erase: si.Erase}
	if si.Stage != SpaceStageStart {
		return SpaceIntent{}, errors.New("a space's intent not at its start: refused, nothing written")
	}
	if err := f.check(); err != nil {
		return SpaceIntent{}, fmt.Errorf("%w: refused, nothing written", err)
	}
	if err := st.SequencesNaming(f.Key); err != nil {
		return SpaceIntent{}, err
	}
	if err := st.eraseJudged(&f); err != nil {
		return SpaceIntent{}, err
	}
	in := &sequenceIntent{top: st.Cfg.Data, dir: filepath.Join(st.StatePath(sequencesFolder), f.ID)}
	if err := os.MkdirAll(filepath.Dir(in.dir), 0o700); err != nil {
		return SpaceIntent{}, err
	}
	if err := os.Mkdir(in.dir, 0o700); err != nil { // never into another's folder, which a failure below would remove
		return SpaceIntent{}, err
	}
	file := filepath.Join(in.dir, "intent.json")
	if err := writeJSONDurable(file, f); err != nil {
		return SpaceIntent{}, errors.Join(fmt.Errorf("a space's intent: %w", err), in.remove()) // no intent.json put there
	}
	err := atomicfile.SyncDirs(in.top, in.dir) // writeJSONDurable passes over a folder it can't sync
	if err == nil {
		return f.intent(), nil
	}
	left := in.remove()
	if _, there := os.Lstat(file); errors.Is(there, os.ErrNotExist) {
		if left = atomicfile.SyncDirs(in.top, in.dir); left == nil { // the deepest folder still there: in.dir may be
			return SpaceIntent{}, fmt.Errorf("a space's intent: %w", err)
		}
	}
	return f.intent(), fmt.Errorf("%w (%w)", ErrEraseBackUnsynced, errors.Join(err, left))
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
// the intent can't be read, or something is at its key past the start
// (eraseKeyFree).
func (st *Store) StageSpaceIntent(id, stage string) error {
	in, err := st.readSpaceIntentID(id)
	if err != nil {
		return err
	}
	at, to := slices.Index(eraseStages, in.space.Stage), slices.Index(eraseStages, stage)
	switch {
	case to < 0 || to != at && to != at+1:
		return fmt.Errorf("the space's intent %s at the stage %q can't go to %q", id, in.space.Stage, stage)
	case to == at:
		return nil
	}
	in.space.Stage = stage
	if err := st.eraseKeyFree(in); err != nil { // judged at the new stage: past the start nothing may be at the key
		return err
	}
	return writeJSONDurable(filepath.Join(in.dir, "intent.json"), *in.space)
}

// RemoveSpaceIntent: the space's intent id removed, once its deletion is
// done; refused where it can't be read whole (never an intent whose
// state isn't known), isn't at the stage SpaceStageClean or has something
// at its key; synced, as one that came back in a power cut would hold a
// new space of the name; an error of that sync is one after the removal.
func (st *Store) RemoveSpaceIntent(id string) error {
	in, err := st.readSpaceIntentID(id)
	if err != nil {
		return err
	}
	if err := st.eraseKeyFree(in); err != nil {
		return err
	}
	if in.space.Stage != SpaceStageClean {
		return fmt.Errorf("the space's intent %s is at the stage %q: kept", id, in.space.Stage)
	}
	if err := in.remove(); err != nil {
		return err
	}
	return atomicfile.SyncDirs(st.Cfg.Data, in.dir)
}

// OpenSpaceIntents: the space intents open now, oldest first, for the
// start to say (the spaces' FinishSpaceMove); an error wrapping
// storage.ErrSequenceUnread, beside those that can be read, where one may
// be a space's and can't be, never read as none (openSpaceIntents).
func (st *Store) OpenSpaceIntents() ([]SpaceIntent, error) {
	open, err := st.openSpaceIntents()
	slices.SortFunc(open, func(a, b spaceIntentFile) int {
		return cmp.Or(strings.Compare(a.At, b.At), strings.Compare(a.ID, b.ID))
	})
	var out []SpaceIntent
	for _, f := range open {
		out = append(out, f.intent())
	}
	return out, err
}

// landingRels: the rels of sl that say its store, as router.For reads
// them: each write's and where it moves from, each Expect's, Also.
func landingRels(sl storage.Landing) []string {
	var rels []string
	for _, w := range sl.Writes {
		rels = append(rels, w.Rel)
		if w.From != "" {
			rels = append(rels, w.From)
		}
	}
	for _, e := range sl.Expect {
		rels = append(rels, e.Rel)
	}
	return append(rels, sl.Also...)
}
