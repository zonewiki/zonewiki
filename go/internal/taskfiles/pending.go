// This file: the registries a write in progress wrote, pending until
// they land with its files (WriteListsOf, landTasks, CommitFilesLocked).

package taskfiles

import (
	"context"
	"errors"
	"path"
	"slices"
	"strconv"
	"sync"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// pendingRegistries: the registries the write in progress wrote, by rel,
// not on disk until they land: each with its text, its path, and the
// stamp the file had when it was first written pending (at; zero: none
// there), which its landing expects. Read by the registry's readers
// (readRegistry, RegistryStamp) for as long as it is pending; dropped at
// Unlock where it never landed, the readers' caches told (changed).
type pendingRegistries struct {
	sync.Mutex
	regs map[string]pendingRegistry
	n    int64 // counts the pending writes: RegistryStamp's word for one
}

type pendingRegistry struct {
	path, text string
	was        []byte // what the file held when it was first written pending
	at         storage.Stamp
	n          int64
}

// lands: the texts p lands as beside its task files (withRegistries):
// before them its own, or where it takes lists away from the one it was
// first written over (was), that one with the lists it adds (nil: none
// added), and after them its own (nil: it takes none away, or either is no
// registry).
func (p pendingRegistry) lands() (before, after *string) {
	was, wok := ParseRegistry(p.was)
	now, ok := ParseRegistry([]byte(p.text))
	without := func(ls []*List, r *Registry) []*List {
		return slices.DeleteFunc(slices.Clone(ls), func(l *List) bool { return r.Find(l.Name) != nil })
	}
	if !wok || !ok || len(without(was.Lists, now)) == 0 {
		return &p.text, nil
	}
	if made := without(now.Lists, was); len(made) > 0 {
		was.Lists = append(was.Lists, made...)
		both := was.Encode()
		before = &both
	}
	return before, &p.text
}

// registryLands: lands of the pending registry at rel.
func (s *Store) registryLands(rel string) (before, after *string) {
	s.pending.Lock()
	defer s.pending.Unlock()
	return s.pending.regs[rel].lands()
}

// takesLists: the pending registry at rel takes lists away (lands).
func (s *Store) takesLists(rel string) bool {
	_, after := s.registryLands(rel)
	return after != nil
}

// takingLists: those of regs that take lists away (takesLists).
func (s *Store) takingLists(regs []string) []string {
	return slices.DeleteFunc(slices.Clone(regs), func(rel string) bool { return !s.takesLists(rel) })
}

// inListsOf: whether a rel is a task file of a list the pending registries
// regs take away.
func (s *Store) inListsOf(regs []string) func(rel string) bool {
	s.pending.Lock()
	defer s.pending.Unlock()
	gone := map[string]bool{}
	for _, reg := range regs {
		p := s.pending.regs[reg]
		was, _ := ParseRegistry(p.was)
		now, _ := ParseRegistry([]byte(p.text))
		for _, l := range was.Lists {
			if now.Find(l.Name) == nil {
				gone[path.Join(path.Dir(reg), ListsDirName, l.Name)] = true
			}
		}
	}
	return func(rel string) bool { return gone[path.Dir(rel)] }
}

// pendingText: the text of rel's pending registry, if there is one.
func (s *Store) pendingText(rel string) (text string, n int64, ok bool) {
	s.pending.Lock()
	defer s.pending.Unlock()
	p, ok := s.pending.regs[rel]
	return p.text, p.n, ok
}

// pend: text pending as the registry at path (rel) from now, expecting
// the file as it is now on disk at its landing (was: what it holds).
func (s *Store) pend(path, rel, text string, was []byte) error {
	s.pending.Lock()
	defer s.pending.Unlock()
	p, ok := s.pending.regs[rel]
	if !ok {
		p.was = was
		info, err := s.Storage().Stat(context.Background(), rel)
		switch {
		case errors.Is(err, storage.ErrNotExist):
		case err != nil:
			return err
		default:
			p.at = info.At
		}
	}
	s.pending.n++
	p.path, p.text, p.n = path, text, s.pending.n
	if s.pending.regs == nil {
		s.pending.regs = map[string]pendingRegistry{}
	}
	s.pending.regs[rel] = p
	return nil
}

// Pending: one of paths is a registry the write in progress wrote and
// hasn't landed (WriteListsOf): what commits paths does so through
// CommitFilesLocked.
func (s *Store) Pending(paths ...string) bool {
	for _, p := range paths {
		if rel, err := s.relOf(p); err == nil {
			if _, _, ok := s.pendingText(rel); ok {
				return true
			}
		}
	}
	return false
}

// written: those of paths already on disk, no registry pending: what a
// refused write commits alone (landAlso); a pending one it made nowhere,
// so it goes with the write.
func (s *Store) written(paths []string) []string {
	return slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return s.Pending(p) })
}

// alsoLanding: paths as a landing's parts: each pending registry among
// them a Durable write of its text expecting the file as it was (regs:
// their rels), every other file as it is (Also).
func (s *Store) alsoLanding(paths []string) (writes []storage.Write, expect []storage.Expect, also, regs []string, err error) {
	s.pending.Lock()
	defer s.pending.Unlock()
	for _, p := range paths {
		rel, err := s.relOf(p)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		reg, ok := s.pending.regs[rel]
		switch {
		case ok && !slices.Contains(regs, rel):
			text := reg.text
			writes = append(writes, storage.Write{Rel: rel, Text: &text, Durable: true})
			expect = append(expect, storage.Expect{Rel: rel, At: reg.at})
			regs = append(regs, rel)
		case !ok && !slices.Contains(also, rel):
			also = append(also, rel)
		}
	}
	return writes, expect, also, regs, nil
}

// landedRegistries: regs no longer pending where their landing, which
// answered d and err, placed them (placedSome: what is on disk now is
// read there; made in part: those d wrote, the landed parts', but one that
// lands twice (lands) only where its last text is there), each
// change counted; kept where it was refused, for a landing of them alone
// (landAlso, of a landing made in part) or the drop at Unlock.
func (s *Store) landedRegistries(regs []string, d storage.Landed, err error) {
	if !placedSome(err) {
		return
	}
	s.pending.Lock()
	defer s.pending.Unlock()
	for _, rel := range regs {
		if madeInPart(err) && (!slices.Contains(d.Written, rel) || s.onlyBefore(rel)) {
			continue
		}
		changed(s.pending.regs[rel].path)
		delete(s.pending.regs, rel)
	}
}

// onlyBefore: the pending registry at rel lands twice (lands) and isn't
// there as it is to be after its task files, or can't be read. Under
// s.pending's lock.
func (s *Store) onlyBefore(rel string) bool {
	p := s.pending.regs[rel]
	if before, after := p.lands(); before == nil || after == nil {
		return false
	}
	raw, _, err := s.readAll(context.Background(), rel)
	return err != nil || string(raw) != p.text
}

// pendingPaths: the paths of the registries of regs still pending.
func (s *Store) pendingPaths(regs []string) []string {
	s.pending.Lock()
	defer s.pending.Unlock()
	var out []string
	for _, rel := range regs {
		if p, ok := s.pending.regs[rel]; ok {
			out = append(out, p.path)
		}
	}
	return out
}

// dropPending: the registries that never landed forgotten (Unlock), the
// readers that may have read them told (changed), each logged: every
// write lands what it wrote, so one left is a write that failed.
func (s *Store) dropPending() {
	s.pending.Lock()
	defer s.pending.Unlock()
	for rel, p := range s.pending.regs {
		oplog.Logf("task files: the registry %s written, not landed: dropped", rel)
		changed(p.path)
	}
	s.pending.regs = nil
}

// pendingStamp: RegistryStamp's word for a pending registry: another
// one for each pending write, never a stamp the store gives.
func pendingStamp(n int64) string { return "pending " + strconv.FormatInt(n, 10) }

// RegistryPending: owner's registry is pending (WriteListsOf, not
// landed): what is read of it is not to be kept by its stamp.
func (s *Store) RegistryPending(owner Owner) bool {
	rel, err := s.fileRel(s.ListsPath(owner))
	if err != nil {
		return false
	}
	_, _, ok := s.pendingText(rel)
	return ok
}

// CommitFilesLocked lands paths, files the write in progress wrote, by
// user ("": Zonewiki) as one version with message, quiet (nobody told)
// or not: the registries pending among them (WriteListsOf) as writes,
// each expecting the file as it was, every other file as it is. A view
// the write holds is given back first. Its errors as Land's.
func (s *Store) CommitFilesLocked(user asker.Asker, message commitwords.Subject, quiet bool, paths ...string) error {
	s.Release()
	writes, expect, also, regs, err := s.alsoLanding(paths)
	if err != nil || len(writes)+len(also) == 0 {
		return err
	}
	d, err := s.Land(user.Name, message, nil, nil, storage.Landing{User: user.Name, Message: string(message), Quiet: quiet,
		Writes: writes, Expect: expect, Also: also, Placing: s.placing(&taskLanding{})})
	s.landedRegistries(regs, d, err)
	return err
}

// placedSome: a landing that answered err placed its files, or some of
// them, which are read there now: none failed, in place but not
// committed (storage.ErrNotCommitted), taken back in part
// (storage.ErrTakeBack), or a landing across stores made in part
// (madeInPart: its first part landed, a task in its new
// file, its old copy left as it was or taken away at the next start);
// false where nothing was placed. An error that says its change wasn't
// made (a pagefiles.WriteError not Written) is false whatever it wraps: the
// landing's own caller stopped before it, as the commit of another's draft
// failed (storage.ErrNotCommitted, that draft's).
func placedSome(err error) bool {
	var w interface{ Written() bool }
	if errors.As(err, &w) {
		return w.Written()
	}
	return err == nil || errors.Is(err, storage.ErrNotCommitted) || errors.Is(err, storage.ErrTakeBack)
}

// madeInPart: err says a change that is made, with something left to do
// about it (pagefiles.WrittenAnyway, which this package can't import: a
// landing across stores whose first part landed, commitTasks').
func madeInPart(err error) bool {
	var w interface{ Written() bool }
	return errors.As(err, &w) && w.Written()
}
