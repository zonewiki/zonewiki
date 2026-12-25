// This file: the undo of what a tag's rename (or an undo of one) changed
// in the lists' registries. Only those texts go back, setting by setting
// (TagSettingsUndoLocked), into the registry as it is now: the text of a
// registry from the history is read to tell what the change did
// (TagSettingsOfCommit), never written.

package tasks

import (
	"cmp"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// TagSettingsOfCommit: the settings the commit v changed in the registries
// among files, a TagSettingsUndo each, read from the history as
// TasksOfCommit reads tasks. Refused where a text can't be read, and where
// the change did anything else to a registry, or can't be told from it
// (TagSettingsBetween), whatever its subject says.
func (tk *Tasks) TagSettingsOfCommit(v storage.VersionAt, files []history.FileChange) ([]*tasklogic.TagSettingsUndo, error) {
	h, err := tk.HistoryIn(v.Store)
	if err != nil {
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoListsUnreadable, v.Short())
	}
	r := &taskUndoTexts{cn: tk, h: h, sha: v.ID}
	var undo []*tasklogic.TagSettingsUndo
	for _, f := range files {
		owner, isLists := tk.TaskFiles.ListsOwner(f.Path)
		before, ok := r.registry(true, f.Path)
		after, okAfter := r.registry(false, f.Path)
		if !isLists || !ok || !okAfter {
			return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoListsUnreadable, v.Short())
		}
		back, ok := tasksyntax.TagSettingsBetween(before, after, f.Path)
		if !ok {
			return nil, refusal.Refuse(msgUndoListsMore, v.Short())
		}
		undo = append(undo, &tasklogic.TagSettingsUndo{Owner: owner, Back: back})
	}
	return undo, nil
}

// registry: the registry rel (text); false where it can't be read or is
// none, never read as an empty one.
func (r *taskUndoTexts) registry(before bool, rel string) (*taskfiles.Registry, bool) {
	text, ok := r.text(before, rel)
	if !ok {
		return nil, false
	}
	return taskfiles.ParseRegistry([]byte(text))
}

// TagSettingsUndoPlan: what undoing the commits versions (files: each
// one's registries) does to settings: each they changed as it was before
// the first of them that changed it, and as the last left it. Refused
// where a commit that isn't among them changed one in between.
func (tk *Tasks) TagSettingsUndoPlan(versions []storage.VersionAt, files map[storage.VersionAt][]history.FileChange) ([]*tasklogic.TagSettingsUndo, error) {
	ordered, err := tk.undoOldestFirst(versions)
	if err != nil {
		return nil, err
	}
	var plan []*tasklogic.TagSettingsUndo
	for _, v := range ordered {
		changed, err := tk.TagSettingsOfCommit(v, files[v])
		if err != nil {
			return nil, err
		}
		for _, c := range changed {
			i := slices.IndexFunc(plan, func(u *tasklogic.TagSettingsUndo) bool { return u.Owner == c.Owner })
			if i < 0 {
				plan = append(plan, c)
				continue
			}
			for s, t := range c.Back {
				if first, ok := plan[i].Back[s]; ok {
					if first.Left != t.To {
						return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoSettingsBetween)
					}
					t.To = first.To
				}
				plan[i].Back[s] = t
			}
		}
	}
	return plan, nil
}

// undoOldestFirst: versions, those of each store in the order it made
// them; refused where one is past its undo window (undoOrder).
func (tk *Tasks) undoOldestFirst(versions []storage.VersionAt) ([]storage.VersionAt, error) {
	out := slices.Clone(versions)
	slices.SortStableFunc(out, func(a, b storage.VersionAt) int { return cmp.Compare(a.Store, b.Store) })
	for start := 0; start < len(out); {
		end := start + 1
		for end < len(out) && out[end].Store == out[start].Store {
			end++
		}
		if of := out[start:end]; len(of) > 1 { // one alone needs no history read
			at, err := tk.undoOrder(of[0].Store)
			if err != nil {
				return nil, err
			}
			for _, v := range of {
				if _, ok := at[v]; !ok {
					return nil, refusal.Refuse(msgUndoTaskTooFarBack, v.Short())
				}
			}
			slices.SortFunc(of, func(a, b storage.VersionAt) int { return cmp.Compare(at[b], at[a]) })
		}
		start = end
	}
	return out, nil
}

// TagSettingsSeen: how many of the settings the undos of changed put back
// are on a view or a list user sees now (tagSettingRefused), for what is
// told of them: a user's own registry keeps their tabs of lists they no
// longer see.
func (tk *Tasks) TagSettingsSeen(user access.Asker, changed []*tasklogic.TagSettingsUndo) (n int) {
	lists := tk.TaskLists(user)
	for _, u := range changed {
		for s := range u.Back {
			if seen, _ := tk.tagSettingRefused(user, u.Owner, s, lists); seen {
				n++
			}
		}
	}
	return n
}

// TagSettingsUndoLocked: the settings of plan put back in the registries
// as they are now (under TaskFiles.Lock, which the caller holds), for
// PendTagSettings; nothing is written. Each has to be as the changes left
// it, or, seen by user, as it was before them already (left so), and user's to change
// today, as its own save asks; one that isn't, or is gone, or can't be
// told from another of its name, refuses the undo whole, in the same words
// whichever it is, so that they tell nothing of a setting user doesn't
// see. A registry that can't be read refuses it too.
func (tk *Tasks) TagSettingsUndoLocked(user access.Asker, plan []*tasklogic.TagSettingsUndo) (*TagSettings, error) {
	undo, lists := &TagSettings{}, tk.TaskLists(user)
	for _, u := range plan {
		if err := tk.MayWriteTasksAt(user, tk.OwnerPlace(u.Owner)); err != nil {
			return nil, err
		}
		r, err := tk.readTagRegistry(u.Owner)
		if err != nil {
			return nil, err
		}
		where := tk.TaskFiles.ListsPath(u.Owner)
		now, set := tasksyntax.TagTexts(r.reg, where), map[tasksyntax.TagSetting]string{}
		for s, t := range u.Back {
			seen, refused := tk.tagSettingRefused(user, u.Owner, s, lists)
			if seen && len(now[s]) == 1 && now[s][0] == t.To {
				continue // as it was already
			}
			if len(now[s]) != 1 || now[s][0] != t.Left || !seen || refused != nil {
				return nil, refusal.RefuseAs(refusal.RefusedConflict, msgUndoSettingsSince)
			}
			set[s] = t.To
		}
		if r.changed = len(set); r.changed > 0 {
			tasksyntax.SetTagTexts(r.reg, where, set)
			undo.Changed += r.changed
			undo.regs = append(undo.regs, r)
		}
	}
	return undo, nil
}
