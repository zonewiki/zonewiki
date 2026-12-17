// The step to format 3 (The step to format 3 in docs/spec/deployment.md):
// every task view's tabs made data. Shaped as a list's rename is: the kept
// names renamed first, then a plan read under the pages' and the task
// files' locks with nothing written, then landed place by place.

package tasks

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasksyntax"
)

// tabStepPlace: what the step lands in one place, in one landing of
// Zonewiki's (LandPlace): its registries pending (WriteListsOf); its
// pages (with the stamps they were read at, At) and its task files, with
// change, the rewrite of their tasks, are where the step's text of pages
// and tasks goes.
type tabStepPlace struct {
	shared.PlaceLanding
	change func(access.Owner, *taskfiles.Task) bool
}

// StepToTabs takes the wiki's task views to format 3, under the pages'
// lock (ph) and the task files', in the order a list's rename takes them:
// every registry read first (tabStepReadable), so one that can't be stops
// it before anything is written; the lists called by a kept name renamed
// (stepKeptNames), each under the task files' lock of its own, as a
// rename is; then, under one lock again, every registry's views given
// their tabs (planTabStep), each place landed in one quiet commit by
// Zonewiki (landTabStep). full: the wiki was in format 2 before this
// start (TabStepScope.Full). An error (a registry that can't be read or
// whose presence can't be told, a rename or a landing that failed) is the
// step's stop: the caller leaves the format as it is, and the next start
// does what is left. A second run writes nothing. A ph not this wiki's
// lock is refused first (CheckHeld).
func (tk *Tasks) StepToTabs(ph shared.PagesHeld, full bool) error {
	if err := tk.CheckHeld(ph, "StepToTabs"); err != nil {
		return err
	}
	owners, err := tk.tabStepReadable()
	if err != nil {
		return err
	}
	if err := tk.stepKeptNames(ph, owners); err != nil {
		return err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	places, err := tk.planTabStep(owners, full)
	if err != nil {
		return err
	}
	return tk.landTabStep(ph, places)
}

// tabStepReadable: the owners whose registries the step takes: every
// owner listed (EveryOwner) and every one whose folder is on disk
// (OwnersOnDisk: a former user's, an unlisted space's), each registry
// read (tabStepRegistry); the first that can't be, or folders that can't
// be listed, is the error.
func (tk *Tasks) tabStepReadable() ([]access.Owner, error) {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	owners := tk.TaskFiles.EveryOwner() // a start's step; no reader
	onDisk, err := tk.OwnersOnDisk()
	if err != nil {
		return nil, fmt.Errorf("the registries on disk can't all be found: %w", err)
	}
	for _, o := range onDisk {
		if !slices.Contains(owners, o) {
			owners = append(owners, o)
		}
	}
	for _, owner := range owners {
		if _, err := tk.tabStepRegistry(owner); err != nil {
			return nil, err
		}
	}
	return owners, nil
}

// tabStepRegistry: owner's registry, strictly (ReadListsStrict), and
// whether there is one (RegistryStamp): nil where there is no file; an
// error, with the file, where it can't be read or its presence can't be
// told, never "none"; the zero Owner's (no one's) is refused
// (taskmodel.ErrNoOwner), never read as no registry.
func (tk *Tasks) tabStepRegistry(owner access.Owner) (*taskfiles.Registry, error) {
	if err := owner.Check(); err != nil {
		return nil, err
	}
	path := tk.TaskFiles.ListsPath(owner)
	stamp, err := tk.TaskFiles.RegistryStamp(owner)
	if err != nil {
		return nil, fmt.Errorf("%s: whether it is there can't be told: %w", path, err)
	}
	if stamp == "" {
		return nil, nil
	}
	reg, err := tk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return reg, nil
}

// stepKeptNames: a list called all or mine (kept names now: My tasks and
// All tasks), in any registry of owners, renamed (stepKeptName).
func (tk *Tasks) stepKeptNames(ph shared.PagesHeld, owners []access.Owner) error {
	for _, owner := range owners {
		for _, kept := range []string{tasksyntax.AllRef, tasksyntax.MineRef} {
			if err := tk.stepKeptName(ph, owner, kept); err != nil {
				return err
			}
		}
	}
	return nil
}

// stepKeptName: owner's list called kept renamed to <kept>-list, or the
// next name free in its registry, by Zonewiki (PlanZonewikisListRename,
// ApplyListRename: its links, pins and tabs follow), under the task
// files' lock of its own: what a rename left pending where it didn't land
// is dropped at its Unlock, never read or landed by what comes after.
// One the rename refuses before anything of it is placed is logged and
// stays; any other error (a registry, task file or page that can't be
// read, a landing that failed, one placed in part) is the error.
func (tk *Tasks) stepKeptName(ph shared.PagesHeld, owner access.Owner, kept string) error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	reg, err := tk.tabStepRegistry(owner)
	if err != nil || reg == nil {
		return err
	}
	l := reg.Find(kept)
	if l == nil {
		return nil
	}
	name := kept + "-list"
	for n := 2; tasksyntax.RegTaken(reg, name, l.Name); n++ {
		name = kept + "-list-" + strconv.Itoa(n)
	}
	ref := tasksyntax.ListRef(owner, l.Name)
	var done *listRename
	plan, err := tk.PlanZonewikisListRename(tasksyntax.ListInfoOf(l, ref), name)
	if err == nil {
		done, err = tk.ApplyListRename(ph, access.Asker{}, plan, "")
	}
	if err == nil {
		return nil
	}
	if _, refused := refusal.RefusalOf(err); refused && done == nil {
		oplog.Logf("the list %s, a name kept for a view now, isn't renamed to %s: %v", ref, name, err)
		return nil
	}
	return fmt.Errorf("the list %s, a name kept for a view now, isn't renamed to %s: %w", ref, name, err)
}

// planTabStep: every registry there is (tabStepRegistry, of owners)
// as format 3 keeps it (StepRegistryTabs), pending (WriteListsOf), and
// the pages and task files whose text changes (planTabStepText), by
// place, nothing written; the first registry that can't be read is the
// error.
func (tk *Tasks) planTabStep(owners []access.Owner, full bool) ([]*tabStepPlace, error) {
	regs := map[access.Owner]*taskfiles.Registry{}
	noLists := true
	for _, owner := range owners {
		reg, err := tk.tabStepRegistry(owner)
		if err != nil {
			return nil, err
		}
		if reg != nil {
			regs[owner] = reg
			noLists = noLists && len(reg.Lists) == 0
		}
	}
	ps := &tabStepPlaces{at: map[place.Place]*tabStepPlace{}}
	for _, owner := range owners {
		reg := regs[owner]
		path := tk.TaskFiles.ListsPath(owner)
		if reg == nil || !tasksyntax.StepRegistryTabs(reg, owner, tasksyntax.TabStepScope{Full: full, NoLists: noLists}, path) {
			continue
		}
		paths, err := tk.TaskFiles.WriteListsOf(owner, reg)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		in := ps.in(tk.OwnerPlace(owner))
		in.Regs = append(in.Regs, paths...)
	}
	if err := tk.planTabStepText(ps, owners, tabStepSources(regs, full)); err != nil {
		return nil, err
	}
	return ps.places, nil
}

// tabStepPlaces: the step's landings, one a place, in the order first
// met.
type tabStepPlaces struct {
	places []*tabStepPlace
	at     map[place.Place]*tabStepPlace
}

// in: p's landing, made where there is none yet.
func (ps *tabStepPlaces) in(p place.Place) *tabStepPlace {
	if ps.at[p] == nil {
		ps.at[p] = &tabStepPlace{PlaceLanding: shared.PlaceLanding{Place: p, At: map[string]storage.Stamp{}}}
		ps.places = append(ps.places, ps.at[p])
	}
	return ps.at[p]
}

// landTabStep lands each place of places in one landing of Zonewiki's
// (LandPlace: quiet, a message that names nothing of it), in order; the
// first that fails, or leaves a task file unread or its files
// uncommitted, stops it, and is the error: the places after it are left
// to the next start (their registries pending are dropped at Unlock).
func (tk *Tasks) landTabStep(ph shared.PagesHeld, places []*tabStepPlace) error {
	for _, p := range places {
		_, unread, err := tk.LandPlace(ph, &p.TheirPlace, p.At, commitwords.ViewsTabsGiven.Say(), p.change)
		if err == nil {
			err = unread
		}
		if err != nil {
			return fmt.Errorf("the task views of %s aren't given their tabs: %w", strings.Join(p.Regs, ", "), err)
		}
	}
	return nil
}
