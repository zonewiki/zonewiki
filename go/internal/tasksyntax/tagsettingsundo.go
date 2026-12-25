// This file: what a change did to the texts of a registry that name tags,
// told from the registry before and after it (TagSettingsBetween), for its
// undo, which puts those texts back one by one (SetTagTexts) and never the
// registry itself.

package tasksyntax

import (
	"slices"
	"zonewiki/internal/taskfiles"
)

// TagTextChange: a setting's text before the changes an undo takes back
// (To) and as they left it (Left).
type TagTextChange struct{ To, Left string }

// TagTexts: the texts of reg that name tags, by their setting
// (EditTagSettings); several where tabs of one set have one name, which
// nothing tells apart.
func TagTexts(reg *taskfiles.Registry, where string) map[TagSetting][]string {
	texts := map[TagSetting][]string{}
	EditTagSettings(reg, where, func(s TagSetting, text string) string {
		texts[s] = append(texts[s], text)
		return text
	})
	return texts
}

// SetTagTexts: each setting of reg that set names given its text;
// everything else stays as it is.
func SetTagTexts(reg *taskfiles.Registry, where string, set map[TagSetting]string) {
	EditTagSettings(reg, where, func(s TagSetting, text string) string {
		if to, ok := set[s]; ok {
			return to
		}
		return text
	})
}

// TagSettingsBetween: the settings that name tags whose text differs
// between the registries before and after a change; ok only where that is
// all the change did: given those texts, before (changed by it) is after,
// so an owner, a pin, a list or a tab that came, went or moved is ok
// false, as is a change of no such text, and of one of two tabs of one
// name in one set.
func TagSettingsBetween(before, after *taskfiles.Registry, where string) (changed map[TagSetting]TagTextChange, ok bool) {
	was, set := TagTexts(before, where), map[TagSetting]string{}
	changed = map[TagSetting]TagTextChange{}
	for s, texts := range TagTexts(after, where) {
		if slices.Equal(texts, was[s]) {
			continue
		}
		if len(texts) != 1 || len(was[s]) != 1 {
			return nil, false
		}
		changed[s], set[s] = TagTextChange{To: was[s][0], Left: texts[0]}, texts[0]
	}
	SetTagTexts(before, where, set)
	return changed, len(changed) > 0 && before.Encode() == after.Encode()
}
