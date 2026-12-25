// What the start asks of a stopped sequence's new copies before it takes
// an old one away: whether they are still there (goneGain), and of moved
// tasks what makes one count as lost, so its old copy is shown again
// (OpenPart.CopyLost).

package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasksyntax"
)

// The reasons noted in the Why of a part in place that put moved tasks,
// with the part after it that is left for one (loseCopy): whether the tasks
// it put hide their old copies is asked anew (OpenPart.CopyLost).
const (
	whyCopyGone   = "the tasks it put there are gone since, not by a change Zonewiki knows: look for them at the old place, or in either space's history"
	whyCopyClosed = "its space is closed since: look for the tasks it put there at the old place, or in either space's history"
)

// loseCopy: part n of in, in place, marked why (whyCopyGone,
// whyCopyClosed) where in moves tasks; written with the note of the part
// left for it (leave).
func (in *sequenceIntent) loseCopy(n int, why string) {
	if in.f.Kind == SequenceTasks && in.f.Parts[n].placed() {
		in.f.Parts[n].Why = why
	}
}

// CopyLost: whether p put moved tasks in a file a start found gone
// (whyCopyGone), or in a space closed since (whyCopyClosed): their old copies
// may be shown again (SettleCopies).
func (p OpenPart) CopyLost() (gone, closed bool) {
	return p.Placed() && p.Why == whyCopyGone, p.Placed() && p.Why == whyCopyClosed
}

// copiesLost: why part i of in, not in place, doesn't follow those before
// it: a file one of them put is gone (goneGain) or, of moved tasks, its space
// closed (intoClosed), each such part marked (loseCopy), and which new copies
// are there (SettleCopies, told which parts' files are gone for certain),
// noted in the record at once where any of it is new. Asked before anything
// else of the part. The error: what can't be told or noted, beside it.
func (st *Store) copiesLost(ctx context.Context, pages Pages, in *sequenceIntent, files []partFile, i int) (string, error) {
	before := slices.Clone(in.f.Parts)
	why, gone, err := st.goneGain(ctx, pages, in, files, i)
	if i == 0 || in.f.Kind != SequenceTasks { // the first's space firstBarred asks, a page's finishPart
		return why, err
	}
	closed, cerr := st.intoClosed(in, files, i)
	copies := in.f.Copies
	if st.SettleCopies != nil {
		o := openOf(in, files)
		for _, n := range gone {
			o.Parts[n].Gone = true
		}
		copies = st.SettleCopies(o, err == nil)
	}
	if !slices.Equal(before, in.f.Parts) || !maps.Equal(copies, in.f.Copies) {
		in.f.Copies = copies
		cerr = errors.Join(cerr, writeJSONDurable(filepath.Join(in.dir, "intent.json"), in.f))
	}
	return cmp.Or(why, closed), errors.Join(err, cerr)
}

// stillLeft: part i of in (files[i]), left before now: of moved tasks asked
// again whether their new copies are lost (copiesLost), noted where that is
// new (over whyTakenBack too, which says the new copy is there), and not cleared then, nor where it can't be told (an error), as the
// old copy may be the only one; else a loss judged by clearLeft.
func (st *Store) stillLeft(ctx context.Context, pages Pages, in *sequenceIntent, i int, files []partFile, keys []storage.StoreKey) error {
	p, why := &in.f.Parts[i], ""
	if in.f.Kind == SequenceTasks {
		lost, err := st.copiesLost(ctx, pages, in, files, i)
		if why = lost; (p.Why == "" || p.Why == whyTakenBack) && lost != "" {
			p.Why = lost
			err = errors.Join(err, in.note(i, partLeft, "", nil, ""))
		}
		if err != nil {
			return fmt.Errorf("its part in the store %q, left, can't be asked again: %w", p.Store, err)
		}
	}
	if files[i].loses() && why == "" {
		return st.clearLeft(ctx, pages, in, i, files[i], keys)
	}
	return logLeft(in.f.ID, *p, files[i], p.Why)
}

// goneGain: why part i of in (files[i]), a loss, a part before one (a
// list's entry leaves its old lists.json before its task files go) or any
// of moved tasks (their old file is mostly rewritten, not taken away),
// doesn't follow those before it, all in place: a file one of them put
// (partEnds: not taken away) isn't there now, whatever the others hold, of
// moved tasks one not meant to go (unmeant), each such part marked where a
// task file is (loseCopy), and among gone unless its history couldn't be
// asked why; "" where all are or i is none of these. A history that lost the
// move doesn't count where part i is in place and the tasks it names are in the
// new space now (settledInPlace). The error: what can't be read or asked, that
// too, beside it.
func (st *Store) goneGain(ctx context.Context, pages Pages, in *sequenceIntent, files []partFile, i int) (why string, gone []int, untold error) {
	tasks := in.f.Kind == SequenceTasks
	if !tasks && !slices.ContainsFunc(files[i:], partFile.loses) {
		return "", nil, nil
	}
	for n, f := range files[:i] {
		now, err := st.gainNow(ctx, pages, f)
		var asked error
		if tasks {
			now, asked = unmeant(ctx, pages, in.f.Parts[n], now)
			err = errors.Join(err, asked)
		}
		if now.lost {
			settled, serr := st.settledInPlace(ctx, pages, files[:i], files[i])
			now.lost, err = !settled && serr == nil, errors.Join(err, serr)
		}
		switch {
		case len(now.gone) > 0 && why == "":
			why = fmt.Sprintf("a file it put in the store %q is gone: the old copy stays", f.Store)
		case now.lost && why == "":
			why = fmt.Sprintf("the history of the store %q no longer has the change that put its files there, and they are others now: the old copy stays", f.Store)
		}
		if err != nil {
			untold = err
		}
		if now.lost || slices.ContainsFunc(now.gone, f.putsText) {
			in.loseCopy(n, whyCopyGone)
			if asked == nil {
				gone = append(gone, n)
			}
		}
	}
	return why, gone, untold
}

// settledInPlace: whether f, a part of moved tasks, follows the parts before
// it though the history of one's store lost the move (a power cut took the
// commit, and the file was saved over since): all of f is in place, so nothing
// is left to take away, and the spaces of before hold each task f names now
// (HoldsTask), not as an earlier start found it: the file may be an older copy
// by now. An error, never true, where f's files can't be read or whether a task
// is there can't be told.
func (st *Store) settledInPlace(ctx context.Context, pages Pages, before []partFile, f partFile) (bool, error) {
	mark := history.TaskMarkOfMessage(f.Message)
	if len(mark.Tasks) == 0 || mark.MoreTasks > 0 || st.HoldsTask == nil {
		return false, nil
	}
	if j, err := judgePart(ctx, pages, f); err != nil || j.placed < j.of {
		return false, err
	}
	var put []string
	for _, b := range before {
		_, rels := partEnds(b)
		put = append(put, rels...)
	}
	for _, id := range mark.Tasks {
		switch there, told := st.HoldsTask(put, id); {
		case !there && !told:
			return false, fmt.Errorf("whether the task %s is in the space it moved to can't be told: a task file there can't be read", id)
		case !there:
			return false, nil
		}
	}
	return true, nil
}

// gainFiles: the files a part in place put, as they are now: those not
// there (gone), those with other bytes than it put (changed); lost: its
// history no longer has it, so what is there may be from before it.
type gainFiles struct {
	gone, changed []string
	lost          bool
}

// gainNow: the files f, a part in place, put (partEnds: not taken away),
// as they are now; an error where one can't be read, with what the others
// are. One that pages say isn't there while something is at its place on
// disk can't be read: its store isn't listed now (its space's file or its
// user gone), and may be again.
func (st *Store) gainNow(ctx context.Context, pages Pages, f partFile) (now gainFiles, untold error) {
	end, rels := partEnds(f)
	for _, rel := range rels {
		if end[rel].gone {
			continue
		}
		read, err := sequenceRead(ctx, pages, rel)
		switch {
		case err != nil:
			untold = fmt.Errorf("its gain in the store %q can't be judged: %w", f.Store, err)
		case read.sum != "" && !end[rel].holds(read):
			now.changed = append(now.changed, rel)
		case read.sum == "":
			if _, err := os.Lstat(filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))); err == nil {
				untold = fmt.Errorf("its gain in the store %q can't be read: something is at its place, but the wiki may list no such space now", f.Store)
				continue
			}
			now.gone = append(now.gone, rel)
		}
	}
	return now, untold
}

// unmeant: now, the files of the part p of moved tasks, without those
// gone on purpose, as its store's history tells: the newest version after
// p's that touched the file took it away. All stay where it tells no such
// thing: no version noted, p's no longer in that history (lost, also where
// another file is there: a space put back from an older copy), or, logged,
// a history that can't be asked: gone and not told why is never read as
// meant. An error where it can't be asked. Files as p put them ask nothing.
func unmeant(ctx context.Context, pages Pages, p intentPart, now gainFiles) (gainFiles, error) {
	if p.Version == "" || len(now.gone)+len(now.changed) == 0 {
		return now, nil
	}
	h, err := pages.HistoryOf(p.Store)
	var stay []string
	for _, rel := range slices.Concat(now.gone, now.changed) {
		meant := false
		if err == nil {
			err = h.Log(ctx, storage.LogAsk{Rel: rel, After: storage.Version(p.Version), Max: 1, Files: true}, func(c storage.Change) bool {
				meant = slices.ContainsFunc(c.Files, func(f storage.FileChange) bool { return f.Rel == rel && f.How == storage.Removed })
				return false
			})
		}
		if slices.Contains(now.gone, rel) && (err != nil || !meant) {
			stay = append(stay, rel)
		}
	}
	now.gone = stay
	switch {
	case errors.Is(err, storage.ErrNoVersion):
		now.lost = true
	case err != nil && len(stay) > 0:
		oplog.Logf("whether the files %v were taken away on purpose can't be told, so their old copies stay: %v", stay, err)
		fallthrough
	case err != nil:
		return now, fmt.Errorf("the history of the store %q can't be asked for its gain: %w", p.Store, err)
	}
	return now, nil
}

// putsText: whether a write of f puts a text at rel: a task file, no
// upload.
func (f partFile) putsText(rel string) bool {
	return slices.ContainsFunc(f.Writes, func(w partWrite) bool { return w.Rel == rel && w.Text != nil })
}

// overShown: why f, a part of in still to land, is left: it writes a file
// where an earlier move's old copy is shown again, or may be at a later start
// (CopyLost). It was written down while that copy was hidden, so it lacks it,
// and landing it would drop the only one. "" where it writes no such file,
// nothing asked where it writes no task file at all. An error where the open
// sequences can't be told, and where it waits for an earlier move (At; of the
// same time none, or two would wait for each other) that is still to write
// there.
func (st *Store) overShown(in *sequenceIntent, f partFile) (string, error) {
	if !slices.ContainsFunc(f.Writes, func(w partWrite) bool { return tasksyntax.IsTaskFile(w.Rel) }) {
		return "", nil
	}
	open, err := st.OpenSequences()
	if err != nil {
		return "", err
	}
	for _, o := range open {
		switch {
		case o.ID == in.f.ID || o.Kind != SequenceTasks && !o.Unreadable:
			continue
		case o.Unreadable:
			return "", fmt.Errorf("whether the open sequence %s keeps an old copy its files hold can't be told: it can't be read", o.ID)
		}
		lost := slices.ContainsFunc(o.Parts, func(p OpenPart) bool { gone, closed := p.CopyLost(); return gone || closed })
		for _, p := range o.Parts {
			switch {
			case p.Placed() || !slices.ContainsFunc(f.Writes, func(w partWrite) bool { return slices.Contains(p.Rels, w.Rel) }):
				continue
			case p.Pending() && o.At < in.f.At:
				return "", fmt.Errorf("its part in the store %q waits for the earlier open sequence %s, which writes the same file", f.Store, o.ID)
			case lost:
				return fmt.Sprintf("a file it writes in the store %q keeps an old copy the open sequence %s shows again", f.Store, o.ID), nil
			}
		}
	}
	return "", nil
}
