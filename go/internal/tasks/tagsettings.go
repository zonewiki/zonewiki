// This file: a tag's rename in the settings that name tags (tabs' filters,
// "Tags of a new task"): which of those a user sees it reaches, each asked
// of who may change it (PlanTagSettings), then pended for the rename's own
// landing (PendTagSettings). The texts themselves are tasksyntax's
// (EditTagSettings).

package tasks

import (
	"fmt"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// TagSettings: what a tag's rename makes of the settings that name it and
// that its user sees; no list, tab or place is named to anyone by it.
type TagSettings struct {
	Seen   bool // one of them names the tag
	Shared bool // one that isn't the user's own does
	// Changed: how many are renamed. Kept: how many stay as the user may
	// not change them; Misfits: as the new name can't stand there (a
	// filter grown too long, a character a tab can't hold).
	Changed, Kept, Misfits int
	regs                   []tagRegistry
}

// tagRegistry: a registry the rename (or its undo) changes, as it is to
// be, the stamp from before it was read, and how many settings change.
type tagRegistry struct {
	owner   access.Owner
	reg     *taskfiles.Registry
	at      string
	changed int
}

// ChangedOf: how many settings of owner's registry are changed.
func (p *TagSettings) ChangedOf(owner access.Owner) int {
	for _, r := range p.regs {
		if r.owner == owner {
			return r.changed
		}
	}
	return 0
}

// readTagRegistry: owner's registry, to change its settings under the task
// files' lock, which the caller holds; one that can't be read is an error.
func (tk *Tasks) readTagRegistry(owner access.Owner) (r tagRegistry, err error) {
	r.owner = owner
	if r.at, err = tk.TaskFiles.RegistryStamp(owner); err != nil {
		return r, err
	}
	r.reg, err = tk.TaskFiles.ReadListsStrict(owner)
	return r, err
}

// PlanTagSettings: what renaming the tag old (lowercase) to name changes
// in the registries of owners, those whose tasks user sees; nothing is
// written (PendTagSettings, whose caller holds the task files' lock from
// before this read on). A registry that can't be read refuses it, never read
// as one without the tag.
func (tk *Tasks) PlanTagSettings(user access.Asker, owners []access.Owner, old, name string) (*TagSettings, error) {
	plan := &TagSettings{}
	for _, o := range owners {
		r, err := tk.readTagRegistry(o)
		if err != nil {
			return nil, err
		}
		plan.regs = append(plan.regs, r)
	}
	lists := tk.TaskLists(user)
	changed := plan.regs[:0]
	for _, r := range plan.regs {
		if tasksyntax.EditTagSettings(r.reg, tk.TaskFiles.ListsPath(r.owner), func(s tasksyntax.TagSetting, text string) string {
			n, names := tagRenamedIn(s, text, old, name)
			if !names {
				return text
			}
			seen, refused := tk.tagSettingRefused(user, r.owner, s, lists)
			if !seen {
				return text
			}
			plan.Seen, plan.Shared = true, plan.Shared || !r.owner.Personal()
			switch {
			case n == text:
			case refused != nil:
				plan.Kept++
			case s.Check(n) != nil || s.Key != tasksyntax.NewTasksKey && !tasksyntax.FilterTakesTag(name):
				plan.Misfits++
			default:
				plan.Changed++
				r.changed++
				return n
			}
			return text
		}) {
			changed = append(changed, r)
		}
	}
	plan.regs = changed
	return plan, nil
}

// tagRenamedIn: the text of the setting s with the tag old (lowercase)
// renamed to name, and whether it names old at all.
func tagRenamedIn(s tasksyntax.TagSetting, text, old, name string) (n string, names bool) {
	if s.Key != tasksyntax.NewTasksKey {
		return tasksyntax.RenameTagInFilter(text, old, name), tasksyntax.RenameTagInFilter(text, old, "\x00") != text
	}
	tags := taskmodel.CleanTags(strings.Split(text, ","))
	_, names = tasklogic.RenamedTags(tags, old, "\x00")
	if renamed, changed := tasklogic.RenamedTags(tags, old, name); changed {
		return strings.Join(renamed, ","), names
	}
	return text, names
}

// tagSettingRefused: whether user sees the setting s of owner's registry
// (one on a view or a list they see: a key no view reads, one's own tabs
// of a list that is gone, private or not seen are none), and why they may
// not change it, asked as its own save asks: a list's shared tabs and tags
// listForManage, All tasks' AllTasksRefused, their own tabs
// OwnRegistryRefused. Their own tabs of a list whose tasks they only read
// stay too (MayWriteTasksAt): those tasks keep the tag the tabs show.
func (tk *Tasks) tagSettingRefused(user access.Asker, owner access.Owner, s tasksyntax.TagSetting, lists map[string]tasksyntax.ListInfo) (seen bool, refused error) {
	own := owner.Personal() && owner == tk.InboxOwner(user) // the shared one for who has no private folder
	switch {
	case s.Key == tasksyntax.OwnListTabsKey:
		l, ok := lists[s.List]
		if !own || !ok || l.Private() || !tk.CanSeeList(user, l) {
			return false, nil
		}
		if err := tk.OwnRegistryRefused(user); err != nil {
			return true, err
		}
		return true, tk.MayWriteTasksAt(user, tk.OwnerPlace(l.Owner))
	case s.List != "":
		ref := tasksyntax.ListRef(owner, s.List)
		if _, ok := lists[ref]; !ok {
			return false, nil
		}
		_, err := tk.listForManage(user, ref, lists)
		return true, err
	case owner.Shared():
		if s.Key != tasksyntax.NewTasksKey && s.Key != tasksyntax.SharedAllTabs.Key() {
			return false, nil
		}
		return true, tk.AllTasksRefused(user)
	case own && s.Key != tasksyntax.NewTasksKey:
		return true, tk.OwnRegistryRefused(user)
	}
	return false, nil
}

// PendTagSettings: the registries plan changes pended (WriteListsLocked)
// under the lock PlanTagSettings was called in; their paths, for the
// landing that takes them along (TaskFiles.WithPendingLocked). One changed
// since it was read is taskfiles.ErrChanged.
func (tk *Tasks) PendTagSettings(user access.Asker, plan *TagSettings) ([]string, error) {
	var paths []string
	for _, r := range plan.regs {
		if at, err := tk.TaskFiles.RegistryStamp(r.owner); err != nil || at != r.at {
			return nil, fmt.Errorf("the registry of %s since its read (%v): %w", r.owner, err, taskfiles.ErrChanged)
		}
		path, err := tk.TaskFiles.WriteListsLocked(user, r.owner, r.reg)
		if err != nil {
			return nil, err
		}
		paths = append(paths, path...)
	}
	return paths, nil
}
