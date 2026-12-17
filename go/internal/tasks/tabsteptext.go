// The step to format 3 (The step to format 3 in docs/spec/deployment.md):
// the text of every page and task, its [[tasks: …]] as format 3 reads
// them (tasksyntax.StepTabsText), planned beside the registries and
// landed with them, place by place (StepToTabs).

package tasks

import (
	"context"
	"fmt"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// tabStepSources: what the text rules read of regs (every registry there
// is, as the step leaves them): All tasks' set, the main registry's; a
// list's own set and owner, by its address read in a space (a list there
// without tabs has Open alone; one no registry has is none); and whether
// every reader of a place's text sees the main space (Within, the rule a
// rename inside the main space follows in a space by: FollowsInto).
func (tk *Tasks) tabStepSources(regs map[access.Owner]*taskfiles.Registry, full bool) tasksyntax.TabStepSources {
	set := func(raw []byte) []tasksyntax.TaskTab {
		tabs, _ := tasksyntax.DecodeTabs(raw)
		return tabs
	}
	src := tasksyntax.TabStepSources{Full: full}
	if reg := regs[taskmodel.SharedOwner]; reg != nil {
		src.All = set(reg.Raw(tasksyntax.SharedAllTabs.Key()))
	}
	src.List = func(ref string, home access.Owner) ([]tasksyntax.TaskTab, access.Owner, bool) {
		owner, name, ok := tasksyntax.AddressedList(ref, home, home)
		reg := regs[owner]
		if !ok || reg == nil || reg.Find(name) == nil {
			return nil, owner, false
		}
		return set(reg.Find(name).Extra["tabs"]), owner, true
	}
	main := tk.OwnerPlace(taskmodel.SharedOwner)
	src.SeesMain = func(home access.Owner) bool { return tk.Within(tk.OwnerPlace(home), main) }
	return src
}

// planTabStepText: into ps, the pages (IterPagesStrict) and the task
// files of owners (Files) whose text the step changes (StepTabsText, by
// src), each in its place's landing, nothing written: a page with its new
// text and its read's stamp, a task file to be rewritten as it is read
// at the landing (tabStepPlace.change). One that can't be read is logged
// and left as it is; a listing that fails is the error: the step stops,
// and the next start does it.
func (tk *Tasks) planTabStepText(ps *tabStepPlaces, owners []access.Owner, src tasksyntax.TabStepSources) error {
	pages, err := tk.IterPagesStrict()
	if err != nil {
		return fmt.Errorf("the pages can't be listed: %w", err)
	}
	for _, page := range pages {
		text, at, err := tk.PageStore().Read(context.Background(), page.Slug)
		if err != nil {
			oplog.Logf("%s: can't be read, its task views are left as they are: %v", page.Slug, err)
			continue
		}
		if !tasksyntax.TasksRE.MatchString(text) {
			continue // no embed: its place isn't asked (PlaceOf reads the guides' pulls)
		}
		if n := tasksyntax.StepTabsText(text, tk.ListsHome(page.Slug), src, page.Slug); n != text {
			in := ps.in(tk.PlaceOf(page.Slug))
			in.Pages, in.At[page.Path] = append(in.Pages, pagefiles.FileWrite{Path: page.Path, Text: &n}), at
		}
	}
	files, err := tk.TaskFiles.Files(owners)
	if err != nil {
		return fmt.Errorf("the task files can't be listed: %w", err)
	}
	rewrite := func(o access.Owner, t *taskfiles.Task, where string) bool {
		changed := false
		for _, field := range []*string{&t.Title, &t.Description} {
			if n := tasksyntax.StepTabsText(*field, o, src, where); n != *field {
				*field, changed = n, true
			}
		}
		return changed
	}
	change := func(o access.Owner, t *taskfiles.Task) bool { return rewrite(o, t, "task "+t.ID) }
	for _, f := range files {
		tasks, err := tk.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			oplog.Logf("%s: can't be read, its tasks' task views are left as they are: %v", f.Path, err)
			continue
		}
		if slices.ContainsFunc(tasks, func(t *taskfiles.Task) bool { return rewrite(f.Owner, t.Clone(), "") }) {
			in := ps.in(tk.OwnerPlace(f.Owner))
			in.Tasks, in.change = append(in.Tasks, f), change
		}
	}
	return nil
}
