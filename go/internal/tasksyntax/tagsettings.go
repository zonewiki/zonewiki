// This file: the texts of a registry that name tags (a tab's filter, the
// "Tags of a new task" of a list and of All tasks), read and changed one by
// one in place (EditTagSettings), and a filter with a tag renamed
// (RenameTagInFilter).

package tasksyntax

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
)

// TagSetting: which text of a registry that names tags: the key it is
// under (Key: new, tabs, mine_tabs, inbox_tabs, all_tabs, list_tabs), the
// list it is of ("" All tasks' or a view's): its name for new and tabs,
// its address for list_tabs; and the tab's name ("" for new).
type TagSetting struct {
	Key, List, Tab string
}

// NewTasksKey: the key of a "Tags of a new task" (TagSetting), whose
// text is tags with commas; every other key's is a tab's filter.
const NewTasksKey = "new"

// OwnListTabsKey: the key of a user's own tabs of lists (TagSetting,
// listTabsKey).
const OwnListTabsKey = listTabsKey

// Check: why s can't hold text, nil where a save would take it: a reader
// leaves out a setting it wouldn't (lenientTabs, ValidSettings).
func (s TagSetting) Check(text string) error {
	if s.Key == NewTasksKey {
		_, err := CheckEmbedSettings(map[string]string{NewTasksKey: text}, AllSettingKeys)
		return err
	}
	if !tabText(strings.TrimSpace(text), 300) {
		return refusal.Refuse(msgTabFilterInvalid)
	}
	return nil
}

// EditTagSettings: each text of reg that names tags handed to edit, which
// answers what it is to be, the text itself to leave it; whether any
// changed. Only that value's bytes change: the tabs and keys beside it, a
// broken one too, stay as the file has them. A setting its reader leaves
// out (a tab checkTab refuses, a filter that is no text, a list_tabs that
// is no object, logged) is not handed on. edit asks TagSetting.Check
// itself. where: the file, for the log.
func EditTagSettings(reg *taskfiles.Registry, where string, edit func(s TagSetting, text string) string) bool {
	changed := false
	newTags := func(settings map[string]string, list string) {
		s, text := TagSetting{Key: NewTasksKey, List: list}, settings[NewTasksKey]
		if text == "" || len(strings.Fields(text)) != 1 || list == "" && s.Check(text) != nil {
			return // as ListInfoOf and ValidSettings leave it out
		}
		if n := edit(s, text); n != text {
			settings[NewTasksKey], changed = n, true
		}
	}
	tabs := func(raw json.RawMessage, key, list string) json.RawMessage {
		n := editTabFilters(raw, func(tab, filter string) string { return edit(TagSetting{key, list, tab}, filter) })
		changed = changed || !bytes.Equal(n, raw)
		return n
	}
	newTags(reg.All, "")
	for _, l := range reg.Lists {
		newTags(l.Settings, l.Name)
		if raw := l.Extra["tabs"]; raw != nil {
			l.Extra["tabs"] = tabs(raw, "tabs", l.Name)
		}
	}
	for _, set := range []TabSet{MineTabs, InboxTabs, SharedAllTabs} { // OwnAllTabs has SharedAllTabs' key
		if raw := reg.Raw(set.Key()); raw != nil {
			reg.SetRaw(set.Key(), tabs(raw, set.Key(), ""))
		}
	}
	if raw := listTabsRaw(reg); raw != nil {
		if members, ok := listTabsMembers(raw); ok {
			reg.SetRaw(listTabsKey, splice(raw, members, func(m listTabsMember) json.RawMessage { return tabs(m.val, listTabsKey, m.name) }))
		} else {
			oplog.Logf("%s: %s: no object, left as it is", where, listTabsKey)
		}
	}
	return changed
}

// editTabFilters: raw, a set of tabs as a registry has it, with the filter
// of each tab a reader takes (checkTab) as edit answers it for the tab's
// name; everything else byte for byte. raw itself where it is no list.
func editTabFilters(raw json.RawMessage, edit func(tab, filter string) string) json.RawMessage {
	items, ok := listItems(raw)
	if !ok {
		return raw
	}
	return splice(raw, items, func(item listTabsMember) json.RawMessage {
		members, ok := listTabsMembers(item.val)
		if !ok {
			return item.val
		}
		o, last := jsonobj.Obj{}, 0 // of a key written twice the last counts, as jsonobj reads it
		for i, m := range members {
			if o[m.name] = m.val; m.name == "filter" {
				last = i
			}
		}
		t, err := checkTab(tabOf(o))
		if err != nil || o["filter"] == nil || o["filter"][0] != '"' {
			return item.val
		}
		was := o.Str("filter")
		n := edit(t.Name, was)
		if n == was {
			return item.val
		}
		return splice(item.val, members[last:last+1], func(listTabsMember) json.RawMessage { return json.RawMessage(jsonobj.Text(n)) })
	})
}

// listItems: the items of raw, a JSON list, each as written, with no name;
// ok false when raw is no list.
func listItems(raw json.RawMessage) (items []listTabsMember, ok bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return nil, false
	}
	for dec.More() {
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, false
		}
		items = append(items, listTabsMember{val: val, at: int(dec.InputOffset()) - len(val)})
	}
	return items, true
}

// splice: raw with the value of each of its members (in the file's order)
// as value gives it, the bytes between them as they are.
func splice(raw json.RawMessage, members []listTabsMember, value func(listTabsMember) json.RawMessage) json.RawMessage {
	var b bytes.Buffer
	done := 0
	for _, m := range members {
		b.Write(raw[done:m.at])
		b.Write(value(m))
		done = m.at + len(m.val)
	}
	b.Write(raw[done:])
	return b.Bytes()
}

// jsSpace: what cuts the words of a tab's filter, inside a regexp's
// class: JavaScript's \s, as TasksCore.parseFilter cuts them, which has
// U+FEFF and not U+0085, unlike unicode.IsSpace.
const jsSpace = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

var (
	jsSpaceRE = regexp.MustCompile(`[` + jsSpace + `]`)
	tagWordRE = regexp.MustCompile(`(?:^|[` + jsSpace + `])-?#[^` + jsSpace + `]*`) // a tag word of a filter, with the space before it
)

// RenameTagInFilter: a tab's filter with the tag old (lowercase) renamed
// as the browser reads one (TasksCore.parseFilter): in its words that
// start with # or -#, each part between pipes that is, but for one # it
// starts with, the whole tag in any case. No comma cuts a word, unlike an
// embed's tag= (renameInFilter); any other word is text.
func RenameTagInFilter(filter, old, name string) string {
	return tagWordRE.ReplaceAllStringFunc(filter, func(word string) string {
		at := strings.Index(word, "#")
		return word[:at] + filterPartRE.ReplaceAllStringFunc(word[at:], func(part string) string {
			bare := strings.TrimPrefix(part, "#")
			if strings.ToLower(partName(bare)) != old {
				return part
			}
			return part[:len(part)-len(bare)] + strings.ReplaceAll(name, "|", `\|`)
		})
	})
}

// FilterTakesTag: a word of a filter can hold the tag name: it has none
// of the spaces that end one.
func FilterTakesTag(name string) bool { return !jsSpaceRE.MatchString(name) }
