// A change that reaches several of the wiki's stores, landed as a
// sequence (LandSequence): one landing per store and round, cut so that
// a stop between two of them never loses anything (gains before losses),
// each with its own words and a trailer naming the sequence; a landing in
// one store landed as LandWrites lands it.

package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// The kinds of a Sequence: a move of pages, folders, lists or spaces
// (SequenceMove) and of tasks between owners (SequenceTasks), whose parts
// are marked Zone-Move; a tag's rename (SequenceTag) and an undo of
// changes in several stores (SequenceUndo, in 0.10's records alone), marked Zone-Step.
const (
	SequenceMove  = "move"
	SequenceTasks = "tasks"
	SequenceTag   = "tag"
	SequenceUndo  = "undo"
)

// Sequence: how a landing across stores is said, part by part.
// For the wiki's layers alone: a door that cut one itself would land a
// change in part.
type Sequence struct {
	Kind string // one of the kinds above; another refuses the landing
	// Say: the words of part p, Zonewiki's own on one line, of p.Key's
	// files alone: no summary, no source, no other store's name or rel
	// (the landing's message says the whole change: LandSequence keeps
	// only its assistant mark). Not called for a landing in one store,
	// which keeps the landing's message.
	Say func(p SequencePart) commitwords.Subject
	// Tasks: the ids of the tasks a part changes, of its writes' rels,
	// named in its trailers (history.TaskTrailers); nil: none.
	Tasks func(rels []string) []string
	// Pairs: a move's old and new rels (the pairing), recorded in its
	// intent; nil for any other.
	Pairs [][2]string
}

// SequencePart: a part of a sequence, as Say is told it: its store, its
// round, and what its writes do (any of the three).
type SequencePart struct {
	Key storage.StoreKey
	// Round: 0 for the first; a part of a later one lands after every
	// write of the rounds before, in every store (a task landing's
	// losses after its gains: sequenceRounds).
	Round   int
	Puts    bool // a write puts a text or bytes: a new file or a rewrite
	Removes bool // a write takes a file away
	Moves   bool // a write moves a file within the store (From)
}

// Loses: p takes a file away (Removes). A part that puts never also
// removes (cutSequence keeps a store's removals in a part of their
// own), and no part that puts lands after one that loses. A rewrite is
// no loss, in whatever round: a task landing's rewrite that drops a
// task lands in a round after the one its new file gains it in, so a
// stop between them leaves it in two files, never in none.
func (p SequencePart) Loses() bool { return p.Removes }

// SequenceLanded: what LandSequence did: the sequence's id ("" where it
// landed as one) and each part's storage.Landed in the order landed,
// the one that failed last; Stopped where the parts after them were
// not landed as a MayFail write of a part before failed (Landed.Failed)
// and they lose (SequencePart.Loses): what it couldn't gain is kept
// where it was. Left: the stores whose part takes files away and was
// refused as one wasn't as read (storage.ErrChanged): the file stays,
// never tried again; Pending: those whose part failed otherwise, kept
// in the intent for the start; Unknown: those not landed after a note
// of the intent failed, whose intent doesn't read back with them pending
// (unnoted): what the start does with them can't be told.
type SequenceLanded struct {
	ID      string
	Parts   []storage.Landed
	Stopped bool
	Left    []storage.StoreKey
	Pending []storage.StoreKey
	Unknown []storage.StoreKey
	ended   bool // a part after the first, or its note, ended it: made in part, whatever else its error says (InPart)
}

// InPart: err, LandSequence's answer with s, says the change is made
// only in part: a loss left or pending, or a later part that ended the
// sequence (pagefiles.MadeInPart), a part before it committed or not; not where every part is in place,
// some without a version (storage.ErrNotCommitted, as one store answers
// it), nor where nothing landed.
func (s SequenceLanded) InPart(err error) bool {
	return s.ID != "" && pagefiles.WrittenAnyway(err) && (s.ended || len(s.Left)+len(s.Pending)+len(s.Unknown) > 0 || !errors.Is(err, storage.ErrNotCommitted))
}

// Merged: the parts' Landed as one: the first part's Version and
// Parent, every part's Changed and Written (each rel once, where it
// first came), Failed and At (a rel's last stamp), Tells where any
// tells; a single part's as it is.
func (s SequenceLanded) Merged() storage.Landed {
	switch len(s.Parts) {
	case 0:
		return storage.Landed{}
	case 1:
		return s.Parts[0]
	}
	m := storage.Landed{Version: s.Parts[0].Version, Parent: s.Parts[0].Parent, At: map[string]storage.Stamp{}}
	for _, d := range s.Parts {
		m.Changed = appendNew(m.Changed, d.Changed)
		m.Written = appendNew(m.Written, d.Written)
		m.Failed = append(m.Failed, d.Failed...)
		m.Tells = m.Tells || d.Tells
		maps.Copy(m.At, d.At)
	}
	return m
}

// appendNew: to with each of rels it doesn't hold yet added.
func appendNew(to, rels []string) []string {
	for _, rel := range rels {
		if !slices.Contains(to, rel) {
			to = append(to, rel)
		}
	}
	return to
}

// LandSequence: l landed, where its rels lie in one store, as LandWrites lands it, l as handed, seq unasked; where
// they lie in several, cut into parts (cutSequence), each landed by
// LandWrites in its order with seq.Say's words, l's assistant mark
// (history.PartMark: never its summary or source, which say the whole
// change) and the trailers Zone-Move or Zone-Step: <id> (a new id, 16
// hex digits naming nothing) and its tasks' (seq.Tasks), before its
// co-writers'. Refused before anything is written: an unknown kind, no
// Say or a part it says nothing for or more than a line, a draft, what cutSequence refuses, a landing the wiki
// has no room for (CheckRoom of all its parts, unless it AsksNoRoom),
// a part whose message doesn't read back as marked with the id
// (CommitMarkOfMessage: another mark in Say's words, the mark after a
// cut line), a part whose co-writers can't be named (coWriterLines), an Expect
// that doesn't hold or can't be read now, a store it takes files from
// with a part of an open sequence still to land (sequenceWaits) and an
// intent that can't be written (beginSequence: the intent in .zone/sequences, written before
// the first part, noted after each, removed after the last). How a
// part's failure is answered: landParts. While it lands, its id is
// noted live, so OpenSequences doesn't list its intent. FinishSequences,
// the start's, is never called here. One held back by an open space's
// deletion is refused before all that (spaceWaits: across stores, naming
// its key at any stage), and one with a file in a store that isn't there,
// closed or not made yet, when it is cut (storeFor), no part landed.
func (st *Store) LandSequence(ctx context.Context, l Landing, seq Sequence) (SequenceLanded, error) {
	if err := st.spaceWaits(l); err != nil {
		return SequenceLanded{}, err
	}
	if !st.acrossStores(l) {
		d, err := st.LandWrites(ctx, l)
		return SequenceLanded{Parts: []storage.Landed{d}}, err
	}
	key, err := sequenceTrailerKey(seq.Kind)
	switch {
	case err != nil:
		return SequenceLanded{}, err
	case seq.Say == nil:
		return SequenceLanded{}, errors.New("a sequence with no words for its parts: refused, nothing written")
	case l.Draft:
		return SequenceLanded{}, errors.New("a draft across stores: refused, nothing written")
	}
	parts, err := st.cutSequence(l)
	if err != nil {
		return SequenceLanded{}, err
	}
	s := SequenceLanded{ID: newSequenceID()}
	st.sequenceLanding(s.ID, true)
	defer st.sequenceLanding(s.ID, false)
	if err := sayParts(seq, key, s.ID, l.Message, parts); err != nil {
		return SequenceLanded{}, err
	}
	if err := st.sequenceAsked(l, parts); err != nil {
		return SequenceLanded{}, awayRefused(err)
	}
	if err := st.sequenceWaits(parts); err != nil {
		return SequenceLanded{}, err
	}
	in, err := st.beginSequence(ctx, s.ID, seq, l, parts)
	if err != nil {
		return SequenceLanded{}, err
	}
	if err := st.landStep(StepIntent, parts[0].l); err != nil {
		return s, err
	}
	return s, st.landParts(ctx, &s, in, parts)
}

// sayParts: each part's message: seq.Say's words (one line), the
// assistant's mark of message, the whole landing's (history.PartMark),
// and the trailers key: id and its tasks' (seq.Tasks). Refused,
// nothing written: words that are empty or more than a line, or a
// message git wouldn't read back as marked id.
func sayParts(seq Sequence, key, id string, message commitwords.Subject, parts []seqPart) error {
	mark := history.PartMark(message)
	for i := range parts {
		say := seq.Say(parts[i].SequencePart)
		switch {
		case strings.TrimSpace(string(say)) == "":
			return fmt.Errorf("a sequence's part in the store %q without a message: refused, nothing written", parts[i].Key)
		case strings.ContainsAny(string(say), "\r\n"):
			return fmt.Errorf("a sequence's part in the store %q said in more than a line: refused, nothing written", parts[i].Key)
		}
		lines := []string{key + ": " + id}
		if seq.Tasks != nil {
			lines = append(lines, history.TaskTrailers(seq.Tasks(partRels(parts[i].l.Writes)))...)
		}
		parts[i].l.Message = history.WithTrailers(say+mark, lines)
		m := history.CommitMarkOfMessage(string(parts[i].l.Message))
		if read := map[string]string{history.MoveTrailerKey: m.Move, history.StepTrailerKey: m.Step}[key]; read != id {
			return fmt.Errorf("a sequence's part in the store %q whose message git wouldn't read as marked %s: refused, nothing written", parts[i].Key, id)
		}
	}
	return nil
}

// landParts: parts landed in their order into s, each noted in the
// intent in, then the step StepPart; the intent removed after the last
// where every part is in place and, for a move, its pairing written
// (closeSequence; where either fails the intent is kept, for the
// start; where a loss was left, kept for an admin, no pairing). Part 1 failing
// ends it, the intent removed: nothing happened (the start lands part 1
// itself only where a kill left it half placed: finishFirst). A later part that
// gains, failing, ends it with its error, made in part (pending in the
// intent, for the start). A part that loses, failing, is Left where
// refused as changed, else Pending, and the parts after it go on: the
// error says the change is made (pagefiles.MadeInPart). A part taken back
// in part (storage.ErrTakeBack) didn't land: part 1 ends it as any failure
// of it, a later one is as one refused as changed (takenBackLater), but
// why noted (whyTakenBack); so is one
// whose files another git put back (storage.ErrPutBack), or one that gains
// and isn't known to be there for good, not synced or not to be looked at
// before its commit (storage.ErrUnsure): no old copy is taken away while its
// new one may go. One that loses and is unsure so is in place, not
// committed. A part that
// writes a file one before it put rests on that text (landRested). In place
// without a version (storage.ErrNotCommitted) a part counts as made.
// A gain that won't land (refused as changed) or whose MayFail write
// failed is noted with the parts that lose after it left, in the one
// write: no loss is pending in the intent unless every gain before it
// is landed or still to be tried. After a failed MayFail write those
// losses aren't landed (Stopped), the intent kept with them left, for
// an admin: the only record that the old copies are stale duplicates
// (removed only where every part is in place, as closeSequence says; a
// gain after them still pending, for the start; the start logs it,
// OpenSequences lists it). A note that
// fails stops before the next part (unnoted). Where it ends early, its
// error says beside why what the parts before it said (beside): one in
// place without a commit is never hidden by a later one's failure.
func (st *Store) landParts(ctx context.Context, s *SequenceLanded, in *sequenceIntent, parts []seqPart) error {
	failed := false
	var held []error // what the parts made with an error said: not committed, a loss left or pending
	for i, p := range parts {
		if failed && p.Loses() { // noted left with the failed gain: the intent kept, for an admin
			s.Stopped, s.ended = true, true
			oplog.Logf("a sequence %s: a write failed, so its part in the store %q, which takes files away, was left: its intent kept for an admin", in.f.ID, p.Key)
			return stoppedAt(p.Key, held)
		}
		var d storage.Landed
		err := error(nil)
		if i > 0 {
			err = st.landStep(StepLand, p.l)
		}
		if err == nil {
			d, err = st.landRested(ctx, p)
		}
		err = in.takenBackLater(i, unsureGain(i, p, err))
		s.Parts = append(s.Parts, d)
		state, end := s.partState(i, p, err)
		switch {
		case end != nil:
			s.ended = i > 0
			return beside(in.ended(parts, i, state, end), held)
		case err != nil:
			held = append(held, err)
		}
		var left []int // a MayFail write failed: no loss after it lands
		if len(d.Failed) > 0 {
			left, in.f.Parts[i].Why = lossesAfter(parts, i), whyWriteFailed
		}
		if err := in.note(i, state, d.Version, left, whyGainFailed); err != nil {
			s.ended = true
			return beside(s.unnoted(in, parts, i, len(left) > 0, err), held)
		}
		if err := st.landStep(StepPart, p.l); err != nil {
			return err
		}
		failed = failed || len(d.Failed) > 0
	}
	if err := st.closeSequence(in); err != nil { // left for the start, which writes the pairing and removes it
		oplog.Logf("a sequence %s landed, left for the next start to remove: %v", in.f.ID, err)
	}
	switch {
	case len(s.Left) > 0:
		return pagefiles.MadeInPart("a change across stores made, an old copy that changed meanwhile or couldn't be taken away left", errors.Join(held...))
	case len(s.Pending) > 0:
		return pagefiles.MadeInPart("a change across stores made, its old copies taken away at the next start", errors.Join(held...))
	}
	return errors.Join(held...)
}

// beside: err, what ended a sequence, first, and what its parts made
// before said (held: landParts); err as it is where they said nothing.
func beside(err error, held []error) error {
	if len(held) == 0 {
		return err
	}
	return errors.Join(append([]error{err}, held...)...)
}

// stoppedAt: landParts' answer where a write failed before its part in the
// store key, which takes files away and isn't landed: made in part where a
// part before it isn't committed either (held).
func stoppedAt(key storage.StoreKey, held []error) error {
	said := fmt.Sprintf("a sequence's write failed, so its part in the store %q, which takes files away, was not landed", key)
	if len(held) == 0 {
		return errors.New(said)
	}
	return pagefiles.MadeInPart(said, errors.Join(held...))
}

// landRested: p landed, refused as changed (storage.ErrChanged) where a
// file a part before it put isn't as that put it (rests).
func (st *Store) landRested(ctx context.Context, p seqPart) (storage.Landed, error) {
	l := p.l
	if len(p.rests) > 0 {
		pages, err := st.openPagesNow()
		if err != nil {
			return storage.Landed{}, err
		}
		l.Expect = slices.Clone(l.Expect)
		for _, e := range p.rests {
			now, err := sequenceRead(ctx, pages, e.Rel)
			switch {
			case err != nil:
				return storage.Landed{}, fmt.Errorf("a sequence's %q, put by a part before, can't be read: %w", e.Rel, err)
			case now.sum != e.SHA256:
				return storage.Landed{}, fmt.Errorf("a sequence's %q, put by a part before: %w", e.Rel, storage.ErrChanged)
			}
			l.Expect = append(l.Expect, storage.Expect{Rel: e.Rel, At: now.at})
		}
	}
	return st.landWrites(ctx, l)
}

// unnoted: landParts' answer where the note after parts[i] failed
// (err), the parts after it not landed. Where a MayFail write failed
// (stopped) and the intent reads back, Stopped: the start keeps the old
// copies (an upload of parts[i] missing: it removes the intent where
// parts[i] is part 1 and has no commit, else leaves it); where it doesn't
// read, each later loss Unknown. Otherwise each later part that loses is
// Pending where the intent reads back with it pending (the start lands
// it), else Unknown: what the start does with it can't be told (the intent
// gone or unreadable: the start can't finish it). The change is made, its
// old copies taken away at the next start, where every later part loses and
// is Pending; else made in part.
func (s *SequenceLanded) unnoted(in *sequenceIntent, parts []seqPart, i int, stopped bool, err error) error {
	var f intentFile
	readErr := readJSON(filepath.Join(in.dir, "intent.json"), &f)
	if stopped && readErr == nil {
		s.Stopped = true
		return pagefiles.MadeInPart("a change across stores made in part, a write beside it failed", err)
	}
	gains := false
	for j := i + 1; j < len(parts); j++ {
		switch {
		case !parts[j].Loses():
			gains = true
		case readErr == nil && j < len(f.Parts) && f.Parts[j].State == partPending:
			s.Pending = append(s.Pending, parts[j].Key)
		default:
			s.Unknown = append(s.Unknown, parts[j].Key)
		}
	}
	if gains || len(s.Unknown) > 0 || len(s.Pending) == 0 {
		return pagefiles.MadeInPart("a change across stores made in part", err)
	}
	return pagefiles.MadeInPart("a change across stores made, its old copies taken away at the next start", err)
}

// partInPlace: the state noted of a part whose landing answered err where
// all of it is in place: partLanded, or partWritten without a version
// (storage.ErrNotCommitted); "" where it isn't: refused, failed, or taken
// back in part (storage.ErrTakeBack, which is an ErrNotCommitted too) or put
// back by another's git before its commit (storage.ErrPutBack), or it isn't
// known to be there for good (storage.ErrUnsure), when
// no part that loses may land after it. The one answer to that, for the
// running sequence (partState, but for an unsure loss) and the start (replayPart).
func partInPlace(err error) string {
	switch {
	case err == nil:
		return partLanded
	case errors.Is(err, storage.ErrTakeBack), errors.Is(err, storage.ErrPutBack), errors.Is(err, storage.ErrUnsure):
		return ""
	case errors.Is(err, storage.ErrNotCommitted):
		return partWritten
	}
	return ""
}

// unsure: err is a landing's whose files are placed, but not known to be there
// for good (storage.ErrUnsure: not synced, or not to be looked at), none known
// to be changed or taken back.
func unsure(err error) bool {
	return errors.Is(err, storage.ErrUnsure) && !errors.Is(err, storage.ErrPutBack) && !errors.Is(err, storage.ErrTakeBack)
}

// unsureGain: err, that of p, parts[i], where p gains and is unsure, as
// one that isn't in place: the first as put back in part
// (notSureWhole), a later one as refused as changed (storage.ErrChanged: left),
// the rest as text, but for the mark storage.ErrUnsure, by which the task
// files' answer tells it. Any other err, a loss's too, as it is.
func unsureGain(i int, p seqPart, err error) error {
	switch {
	case p.Loses() || !unsure(err):
		return err
	case i == 0:
		return pagefiles.NotCommitted(notSureWhole{err})
	}
	return fmt.Errorf("%w: %w: %v", storage.ErrChanged, storage.ErrUnsure, err)
}

// notSureWhole: a first part placed but unsure, answered as one
// put back in part: a storage.ErrTakeBack and an ErrPutBack that doesn't say
// their words, as no write failed and nothing is known to be changed.
type notSureWhole struct{ error }

func (e notSureWhole) Unwrap() []error {
	return []error{storage.ErrTakeBack, storage.ErrPutBack, storage.ErrNotCommitted, e.error}
}

// takenBackLater: err, parts[i]'s, where that is a later part taken back in part
// (storage.ErrTakeBack) or put back (storage.ErrPutBack), as one refused as changed (storage.ErrChanged: left,
// never landed again), by which the callers tell it from one the next start
// finishes; what failed only as text, as no caller may take the sequence for
// uncommitted or for taken back itself. Its Why in the intent (written with
// the note after) says it was taken back, but not of one put back, whose
// files did change. Any other err, part 1's too, as it is.
func (in *sequenceIntent) takenBackLater(i int, err error) error {
	back := errors.Is(err, storage.ErrPutBack)
	if i == 0 || !errors.Is(err, storage.ErrTakeBack) && !back {
		return err
	}
	if !back {
		in.f.Parts[i].Why = whyTakenBack
	}
	return fmt.Errorf("%w: %v", storage.ErrChanged, err)
}

// partState: the state in the intent of parts[i], p, whose landing
// answered err (Left and Pending noted in s), or the error that ends
// the sequence: part 1's as LandWrites says it, a later gain's made in part, left
// where refused as changed or taken back in part (it won't land: nor will
// the losses after it), else pending, to be tried again. An unsure loss
// is in place without a version: nothing rests on it.
func (s *SequenceLanded) partState(i int, p seqPart, err error) (string, error) {
	state := partInPlace(err)
	if p.Loses() && unsure(err) {
		state = partWritten
	}
	switch {
	case state != "":
		return state, nil
	case i == 0:
		return "", pagefiles.StoreAway(err) // its refusal, or what couldn't be taken back
	case p.Loses() && errors.Is(err, storage.ErrChanged):
		s.Left = append(s.Left, p.Key)
		return partLeft, nil
	case p.Loses():
		s.Pending = append(s.Pending, p.Key)
		return partPending, nil
	case errors.Is(err, storage.ErrChanged):
		return partLeft, pagefiles.MadeInPart("a change across stores made in part, a file it was to write changed meanwhile, couldn't be taken back or isn't known to be there for good", err)
	}
	return partPending, pagefiles.MadeInPart("a change across stores made in part, the rest landed at the next start", err)
}

// ended: landParts' answer where parts[i] ended the sequence with end
// (partState): part 1's, the intent removed, also where some of its files may
// lie in the new space (storage.ErrTakeBack, storage.ErrPutBack): every old copy
// is there, and its user is told to make the change again, which an open
// intent would refuse until the next start; a gain
// that won't land noted left with the losses after it; one to be tried
// again as it is, pending.
func (in *sequenceIntent) ended(parts []seqPart, i int, state string, end error) error {
	switch {
	case i == 0:
		if err := in.remove(); err != nil {
			oplog.Logf("a sequence %s, its first part not landed, isn't removed: %v", in.f.ID, err)
		}
	case state == partLeft:
		return errors.Join(end, in.note(i, state, "", lossesAfter(parts, i), whyGainFailed))
	}
	return end
}

// lossesAfter: the indexes of the parts after parts[i] that lose.
func lossesAfter(parts []seqPart, i int) []int {
	var at []int
	for j := i + 1; j < len(parts); j++ {
		if parts[j].Loses() {
			at = append(at, j)
		}
	}
	return at
}

// sequenceAsked: nil where every part of l may land as far as can be
// asked before the first does: room for all of l's adds (CheckRoom,
// unless it AsksNoRoom), each part's co-writers named (coWriterLines),
// each part's message, with those co-writers' lines, naming no rel of
// another store than the part's where the wiki refuses that
// (otherStoresRefused; elsewhere LandWrites replaces such a name as it
// lands), so a later part's refusal lands no part before it.
func (st *Store) sequenceAsked(l Landing, parts []seqPart) error {
	if !l.AsksNoRoom {
		if err := st.CheckRoom(addedBytes(l)); err != nil {
			return err
		}
	}
	for _, p := range parts {
		lines, err := st.coWriterLines(p.l)
		if err != nil {
			return err
		}
		if err := st.otherStoresRefused(history.WithTrailers(p.l.Message, lines), p.Key); err != nil {
			return err
		}
	}
	return nil
}

// acrossStores: l's rels (its Writes', Expects', Paths' and Also's) lie
// in more than one store; false for anything LandWrites answers for
// itself (files on disk alone, a path outside the wiki, a rel in no
// store).
func (st *Store) acrossStores(l Landing) bool {
	if !l.places() {
		return false
	}
	also, err := st.pathRels(l.Message, append(slices.Clip(l.Paths), l.Also...))
	if err != nil {
		return false
	}
	_, err = st.storeFor(storage.Landing{Writes: l.Writes, Expect: l.Expect, Also: also})
	return errors.Is(err, storage.ErrAcrossStores)
}

// sequenceTrailerKey: the trailer key of kind's parts; an error for a
// kind that is none of the four.
func sequenceTrailerKey(kind string) (string, error) {
	switch kind {
	case SequenceMove, SequenceTasks:
		return history.MoveTrailerKey, nil
	case SequenceTag, SequenceUndo:
		return history.StepTrailerKey, nil
	}
	return "", fmt.Errorf("a sequence of the kind %q: refused, nothing written", kind)
}

// newSequenceID: 16 hex digits from crypto/rand.
func newSequenceID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// seqPart: one landing of a sequence, and what Say is told of it.
type seqPart struct {
	SequencePart
	l     Landing
	rests []partExpect // what it finds of the parts before it (restsOn)
}

// cutSequence: l cut into its parts, in the order they land, by the
// store of each rel (storeFor). The Writes are cut into rounds
// (sequenceRounds), and each round into parts (roundParts): per store,
// one of its removals and one of its other writes, each in their
// order, Durable flags kept (and one set at the end of each part of a
// round that ends at a barrier). An
// Expect goes to the first part of its store naming its rel (as a
// write's Rel or From), else to its store's first; Paths and Also to
// their store's first part. User, Quiet, AsksNoRoom and Placing go to
// every part (each part places under storage's contract: Placing is
// never held across two). A part with a Body (an upload's bytes) is
// moved first, of a later round's its bytes alone (bodyFirst). Refused, nothing written: a write moved From
// another store (ErrAcrossStores: the caller hands its text), what
// roundParts and bodyFirst refuse, a part that loses landing before one
// that puts (a removal ahead of a later round's gains), an Expect, Path
// or Also of a store with no write.
func (st *Store) cutSequence(l Landing) ([]seqPart, error) {
	keys, err := st.writeKeys(l.Writes)
	if err != nil {
		return nil, err
	}
	var parts []seqPart
	for r, round := range sequenceRounds(l.Writes, keys) {
		rp, err := roundParts(l, keys, r, round)
		if err != nil {
			return nil, err
		}
		parts = append(parts, rp...)
	}
	if parts, err = bodyFirst(parts); err != nil {
		return nil, err
	}
	if loss := slices.IndexFunc(parts, func(p seqPart) bool { return p.Loses() }); loss >= 0 &&
		slices.ContainsFunc(parts[loss:], func(p seqPart) bool { return p.Puts }) {
		return nil, fmt.Errorf("a sequence whose removal in the store %q would land before a later round's gains: refused, nothing written", parts[loss].Key)
	}
	for _, e := range l.Expect {
		p, err := st.partOf(parts, e.Rel, e.Rel)
		if err != nil {
			return nil, err
		}
		p.l.Expect = append(p.l.Expect, e)
	}
	for _, path := range l.Paths {
		p, err := st.pathPart(parts, l.Message, path)
		if err != nil {
			return nil, err
		}
		p.l.Paths = append(p.l.Paths, path)
	}
	for _, path := range l.Also {
		p, err := st.pathPart(parts, l.Message, path)
		if err != nil {
			return nil, err
		}
		p.l.Also = append(p.l.Also, path)
	}
	return parts, nil
}

// keyOf: the store rel lies in (storeFor of rel alone).
func (st *Store) keyOf(rel string) (storage.StoreKey, error) {
	key, err := st.storeFor(storage.Landing{Also: []string{rel}})
	return key, awayRefused(awayNow(err))
}

// writeKeys: the store of each of ws; refused, the wiki's refusal
// across stores (ErrAcrossStores), where one moves From another store.
func (st *Store) writeKeys(ws []storage.Write) ([]storage.StoreKey, error) {
	keys := make([]storage.StoreKey, len(ws))
	for i, w := range ws {
		k, err := st.keyOf(w.Rel)
		if err != nil {
			return nil, err
		}
		if w.From != "" {
			from, err := st.keyOf(w.From)
			if err != nil {
				return nil, err
			}
			if from != k {
				return nil, pagefiles.AcrossStores(fmt.Errorf("%q moved from %q of the store %q: %w", w.Rel, w.From, from, storage.ErrAcrossStores))
			}
		}
		keys[i] = k
	}
	return keys, nil
}

// pathPart: the part of path's store (partOf, naming no rel), path one
// of a Landing with message.
func (st *Store) pathPart(parts []seqPart, message commitwords.Subject, path string) (*seqPart, error) {
	rels, err := st.pathRels(message, []string{path})
	if err != nil {
		return nil, err
	}
	return st.partOf(parts, rels[0], "")
}

// partOf: the first of parts in the store of of that writes rel (as a
// write's Rel or From), else the first of that store; an error where
// the store has none.
func (st *Store) partOf(parts []seqPart, of, rel string) (*seqPart, error) {
	key, err := st.keyOf(of)
	if err != nil {
		return nil, err
	}
	names := func(w storage.Write) bool { return rel != "" && (w.Rel == rel || w.From == rel) }
	var p *seqPart
	for i := range parts {
		switch {
		case parts[i].Key != key:
		case slices.ContainsFunc(parts[i].l.Writes, names):
			return &parts[i], nil
		case p == nil:
			p = &parts[i]
		}
	}
	if p == nil {
		return nil, fmt.Errorf("%q is of the store %q, which the sequence writes nothing in: refused, nothing written", of, key)
	}
	return p, nil
}

// sequenceRounds: ws, each of the store keys[i], cut into rounds, as
// [from, to) of ws: at every barrier (storage.Write.Durable: the writes
// up to it on disk before any after it is placed), but that a run of
// segments all of one store stays one round, whose part keeps the
// barriers within it. So every write of a round is in place, in every
// store, before a write of the next is placed: a task landing's gains
// in all stores before its losses in any.
func sequenceRounds(ws []storage.Write, keys []storage.StoreKey) [][2]int {
	oneStore := func(r [2]int) bool {
		return !slices.ContainsFunc(keys[r[0]:r[1]], func(k storage.StoreKey) bool { return k != keys[r[0]] })
	}
	var rounds [][2]int
	from := 0
	for i, w := range ws {
		if !w.Durable && i < len(ws)-1 {
			continue
		}
		seg := [2]int{from, i + 1}
		from = i + 1
		if n := len(rounds); n > 0 && oneStore(rounds[n-1]) && oneStore(seg) && keys[rounds[n-1][0]] == keys[seg[0]] {
			rounds[n-1][1] = seg[1]
			continue
		}
		rounds = append(rounds, seg)
	}
	return rounds
}

// roundParts: the parts of round r, l.Writes[round[0]:round[1]]: per
// store, its removals in a part of their own and its other writes (puts,
// moves) in another, each in their order; those that put first, in the
// order of their first write, then those that only move, then those
// that remove. So no removal lands before a put of the round, though
// it costs a store with both a second commit. Of a round that ends at a
// barrier each part does (endAtBarrier). Refused: a rel removed
// and then put again in one store's round (the cut would swap them).
func roundParts(l Landing, keys []storage.StoreKey, r int, round [2]int) ([]seqPart, error) {
	var parts []seqPart
	for i := round[0]; i < round[1]; i++ {
		w := l.Writes[i]
		at := slices.IndexFunc(parts, func(p seqPart) bool { return p.Key == keys[i] && p.Removes == w.Removes() })
		if at < 0 {
			at = len(parts)
			parts = append(parts, seqPart{SequencePart: SequencePart{Key: keys[i], Round: r}, l: Landing{User: l.User, Quiet: l.Quiet, AsksNoRoom: l.AsksNoRoom, Keep: l.Keep, Placing: l.Placing}})
		}
		if !w.Removes() && slices.ContainsFunc(parts, func(p seqPart) bool {
			return p.Key == keys[i] && p.Removes && slices.ContainsFunc(p.l.Writes, func(x storage.Write) bool { return x.Rel == w.Rel || x.Rel == w.From })
		}) {
			return nil, fmt.Errorf("%q removed and then written again in one round of a sequence: refused, nothing written", w.Rel)
		}
		p := &parts[at]
		p.l.Writes = append(p.l.Writes, w)
		p.Puts, p.Removes, p.Moves = p.Puts || w.Puts(), p.Removes || w.Removes(), p.Moves || w.From != ""
	}
	if l.Writes[round[1]-1].Durable {
		for _, p := range parts {
			p.endAtBarrier()
		}
	}
	slices.SortStableFunc(parts, func(a, b seqPart) int { return a.rank() - b.rank() })
	return parts, nil
}

// rank: p's place among its round's parts (roundParts): those that put
// before those that only move, those that remove last.
func (p seqPart) rank() int {
	switch {
	case p.Puts:
		return 0
	case p.Removes:
		return 2
	}
	return 1
}

// textsLast: w's place in the part that puts uploads (bodyFirst): 0 with
// a Body, else 1.
func textsLast(w storage.Write) int {
	if w.Body != nil {
		return 0
	}
	return 1
}

// endAtBarrier: p's last write a barrier (storage.Write.Durable): all p
// writes is on disk before the part after it lands, whatever ZONE_SYNC
// says.
func (p seqPart) endAtBarrier() { p.l.Writes[len(p.l.Writes)-1].Durable = true }

// bodyFirst: parts with the one holding a Body (an upload's bytes, which
// a stop after the first part can't record) moved first; refused where
// two hold one (the wiki's refusal across stores: ErrAcrossStores, as a
// move from another store, a swap of tasks carrying uploads). Of one of a
// later round than the first only the bytes land first, a part of their
// own (bytesApart), its other writes in their round: a rewrite among them
// that drops a task would land before the gain it waits for. An upload's
// bytes alone gain nothing a stop could lose where they land first;
// refused where they touch what the others or an earlier round write.
// In their part the bytes are placed before its other files, in their
// order (refused where one of these writes or moves an upload's name:
// bytesTouched): a stop among these finds every upload in place, and the start
// lands the rest from the intent, which holds the texts but no bytes
// (finishFirst); one among the uploads finds no page or task placed. The
// part ends at a barrier (endAtBarrier), so a crash of the host
// after the old copy went finds them on disk.
func bodyFirst(parts []seqPart) ([]seqPart, error) {
	at := -1
	for i, p := range parts {
		if !slices.ContainsFunc(p.l.Writes, func(w storage.Write) bool { return w.Body != nil }) {
			continue
		}
		if at >= 0 {
			return nil, pagefiles.AcrossStores(fmt.Errorf("an upload's bytes in the parts of the stores %q and %q of a sequence: %w", parts[at].Key, p.Key, storage.ErrAcrossStores))
		}
		at = i
	}
	if at < 0 {
		return parts, nil
	}
	if at > 0 && parts[at].Round > 0 {
		parts, at = bytesApart(parts, at)
		if !bodyAlone(parts, at) {
			return nil, errors.New("an upload's bytes in a later round of a sequence, at a name written or moved before them: refused, nothing written")
		}
	}
	if bytesTouched(parts[at].l.Writes) {
		return nil, errors.New("an upload's bytes at a name another write of its part writes or moves: refused, nothing written")
	}
	slices.SortStableFunc(parts[at].l.Writes, func(a, b storage.Write) int { return textsLast(a) - textsLast(b) })
	parts[at].endAtBarrier()
	return slices.Concat(parts[at:at+1], parts[:at], parts[at+1:]), nil
}

// bytesTouched: a write of ws without a Body writes, or moves a file
// from, a name one with a Body puts: placed before it, the bytes would be
// written over or moved where they weren't meant to.
func bytesTouched(ws []storage.Write) bool {
	return slices.ContainsFunc(ws, func(b storage.Write) bool {
		return b.Body != nil && slices.ContainsFunc(ws, func(w storage.Write) bool { return w.Body == nil && (w.Rel == b.Rel || w.From == b.Rel) })
	})
}

// bytesApart: parts with the writes of parts[at] that hold a Body in a
// part of their own after its others, and where that part is; parts and at
// as they are where it holds no others. The others end at a barrier where
// parts[at] did.
func bytesApart(parts []seqPart, at int) ([]seqPart, int) {
	bytes, others := parts[at], parts[at]
	bytes.l.Writes, others.l.Writes = nil, nil
	others.Puts, others.Moves = false, false // a part with a Body removes nothing (roundParts)
	for _, w := range parts[at].l.Writes {
		if w.Body != nil {
			bytes.l.Writes = append(bytes.l.Writes, w)
			continue
		}
		others.l.Writes = append(others.l.Writes, w)
		others.Puts, others.Moves = others.Puts || w.Puts(), others.Moves || w.From != ""
	}
	if len(others.l.Writes) == 0 {
		return parts, at
	}
	if ws := parts[at].l.Writes; ws[len(ws)-1].Durable {
		others.endAtBarrier()
	}
	bytes.Moves = false
	return slices.Concat(parts[:at], []seqPart{others, bytes}, parts[at+1:]), at + 1
}

// bodyAlone: every write of parts[at] puts an upload's bytes (a Body,
// moving nothing) at a rel no part before it writes or moves a file from
// (of an earlier round, or its own round's others: bytesApart).
func bodyAlone(parts []seqPart, at int) bool {
	earlier := func(rel string) bool {
		return slices.ContainsFunc(parts[:at], func(p seqPart) bool {
			return slices.ContainsFunc(p.l.Writes, func(w storage.Write) bool { return w.Rel == rel || w.From == rel })
		})
	}
	return !slices.ContainsFunc(parts[at].l.Writes, func(w storage.Write) bool { return w.Body == nil || w.From != "" || earlier(w.Rel) })
}

// partRels: the rels ws write, each once, in their order.
func partRels(ws []storage.Write) []string {
	var rels []string
	for _, w := range ws {
		if !slices.Contains(rels, w.Rel) {
			rels = append(rels, w.Rel)
		}
	}
	return rels
}
