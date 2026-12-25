// Two different tasks of one id in an owner's files (a hand copied a task's
// block): a read keeps one (unique, oneOfTwo), so the next write drops the
// other. Its text is in the history first (KeepText), and the log says so.

package taskfiles

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
)

// twinKey: a task's id in one owner's files.
type twinKey struct {
	owner Owner
	id    string
}

// twin: a task as it lies in the file at path, its nth.
type twin struct {
	task *Task
	path string
	nth  int
}

// keepDropped: of files, planned as tl, those that change held olds. Where
// they are to hold fewer tasks of an id than their owner's files had, and
// those weren't alike, each is in the history as it lies before the write goes
// on (KeepText), whose error refuses it, and what the log is to say of them is
// noted (dropped). It goes by what the write has read already, so a write that
// drops none asks nothing.
func (s *Store) keepDropped(tl *taskLanding, files []planned, olds map[string][]*Task) error {
	held, left := twinsIn(files, olds)
	keep := map[string][]*Task{}
	var said []string
	for k, twins := range held {
		if len(left[k]) >= len(twins) || allAlike(twins) {
			continue
		}
		twins, err := s.withoutOldTwins(twins)
		if err != nil {
			return err
		}
		if len(left[k]) >= len(twins) || allAlike(twins) {
			continue
		}
		for _, t := range twins {
			keep[t.path] = append(keep[t.path], t.task)
		}
		stays := left[k]
		if len(stays) == 0 { // moved to another owner's files, or deleted
			stays = plannedOf(files, k.id)
		}
		said = append(said, s.twinsSaid(k, twins, stays))
	}
	if len(said) == 0 {
		return nil
	}
	where := "this wiki keeps no history, so the text of what isn't kept is gone"
	if s.KeepText != nil {
		s.Release() // readers don't wait for git, as in mayDrop
		kept, err := s.KeepText(keep)
		if err != nil {
			return err
		}
		if kept {
			where = "the text of what isn't kept is in the space's history, in the version before this write's"
		}
	}
	slices.Sort(said)
	for _, line := range said {
		tl.dropped = append(tl.dropped, line+"; "+where)
	}
	return nil
}

// twinsIn: by owner and id, the tasks the files that change held (olds) and,
// of the same ids, those the others hold (held), and those files are to hold
// (left). Those without an id are each a task of its own (unique).
func twinsIn(files []planned, olds map[string][]*Task) (held map[twinKey][]twin, left map[twinKey][]*Task) {
	held, left = map[twinKey][]twin{}, map[twinKey][]*Task{}
	for _, f := range files {
		for i, t := range olds[f.path] {
			if k := (twinKey{f.owner, t.ID}); t.ID != "" {
				held[k] = append(held[k], twin{t, f.path, i + 1})
			}
		}
	}
	for _, f := range files {
		_, changes := olds[f.path]
		for i, t := range f.tasks {
			k := twinKey{f.owner, t.ID}
			if len(held[k]) == 0 {
				continue
			}
			left[k] = append(left[k], t)
			if !changes {
				held[k] = append(held[k], twin{t, f.path, i + 1})
			}
		}
	}
	return held, left
}

// plannedOf: the tasks of the id files are to hold, whoever's.
func plannedOf(files []planned, id string) (out []*Task) {
	for _, f := range files {
		for _, t := range f.tasks {
			if t.ID == id {
				out = append(out, t)
			}
		}
	}
	return out
}

// withoutOldTwins: twins without the old copies an open move hides, which are
// no other task (mayDrop has them in the history).
func (s *Store) withoutOldTwins(twins []twin) ([]twin, error) {
	var out []twin
	for _, t := range twins {
		seen, err := s.withoutSuperseded(t.path, []*Task{t.task})
		if err != nil {
			return nil, untold(err)
		}
		if len(seen) > 0 {
			out = append(out, t)
		}
	}
	return out, nil
}

// allAlike: twins are one task, seen more than once.
func allAlike(twins []twin) bool {
	return !slices.ContainsFunc(twins, func(t twin) bool { return !alike(t.task, twins[0].task) })
}

// alike: a and b say the same but for the list, which is their file's to say
// (a task moved to another list, the move stopped between the two files).
func alike(a, b *Task) bool {
	x := *b
	x.List = a.List
	return a.Same(&x)
}

// twinsSaid: the log's words for twins, of which the files are to hold left:
// by file and place in it, never by their text.
func (s *Store) twinsSaid(k twinKey, twins []twin, left []*Task) string {
	at := func(t twin) string {
		rel, err := s.fileRel(t.path)
		if err != nil {
			rel = filepath.Base(t.path)
		}
		return fmt.Sprintf("task %d of %s", t.nth, rel)
	}
	var kept *twin
	if len(left) > 0 {
		kept = s.keptTwin(k.owner, twins, left[0])
	}
	var gone []string
	for i := range twins {
		if kept == nil || &twins[i] != kept && !alike(twins[i].task, kept.task) {
			gone = append(gone, at(twins[i]))
		}
	}
	keeps := "none is"
	if kept != nil {
		keeps = at(*kept) + " is"
	}
	return fmt.Sprintf("task files: different tasks had the one id %s: %s kept, not %s", k.id, keeps, strings.Join(gone, ", "))
}

// keptTwin: which of twins, owner's, the files are to hold as left: the one
// that says the same, else (the write changes it) the one a read takes: the
// open ones first, folder by folder (unique, oneOfTwo).
func (s *Store) keptTwin(owner Owner, twins []twin, left *Task) *twin {
	if i := slices.IndexFunc(twins, func(t twin) bool { return t.task.Same(left) }); i >= 0 {
		return &twins[i]
	}
	dirs := s.dirs(Everyone, owner)
	slices.SortStableFunc(twins, func(a, b twin) int {
		open := func(t twin) int { return min(len(t.task.ClosedAt), 1) }
		in := func(t twin) int { return slices.Index(dirs, filepath.Dir(t.path)) }
		return cmp.Or(cmp.Compare(open(a), open(b)), cmp.Compare(in(a), in(b)))
	})
	tasks := make([]*Task, len(twins))
	for i, t := range twins {
		tasks[i] = t.task
	}
	read := unique(slices.Clone(tasks), s.listedOf(owner))[0]
	return &twins[slices.Index(tasks, read)]
}

// sayDropped: the log told what tl dropped, once it is placed.
func (tl *taskLanding) sayDropped() {
	for _, line := range tl.dropped {
		oplog.Logf("%s", line)
	}
	tl.dropped = nil
}
