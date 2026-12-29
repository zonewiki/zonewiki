// The task lists' registries (lists.json beside the task files): the lists,
// the pins, My tasks' settings and order.

package taskfiles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// The lists: lists.json beside the task files, the shared lists in _tasks/,
// a user's private ones in ~/<user>/home/_tasks/, a group's in
// <group>/_tasks/. A list is a name and its
// settings; a task is in one by naming it (Task.List), and a task's file
// says which registry that name is in. A registry also holds the pins
// (pinned: a user's own in their file, the wiki's in the shared one), the
// settings and the order of My tasks (mine, order) and, the shared one, the
// settings of All tasks.

// ListsName: the registry's file in a tasks folder.
const ListsName = "lists.json"

// ListSettings: a list's settings, in the order its line keeps them. Their
// values are text, as an embed writes them (keep "1"). home "off": the
// list's tasks are left out of My tasks. Any other key of an entry (a
// labels or limit of before format 3, the noshare of an old
// Hide when sharing) is kept as the file has it (Extra).
var ListSettings = []string{"view", "group", "keep", "new", "home"}

// List: a list as its registry keeps it. Owner is not in the file: whose
// registry it was read from (Store.ReadLists).
type List struct {
	Name     string
	Settings map[string]string
	Extra    map[string]json.RawMessage // keys Zonewiki doesn't know, as the file had them
	Owner    Owner
}

// Registry: a lists.json.
type Registry struct {
	Lists   []*List
	Pinned  []string // the pinned lists' names, in order: the pills of the list switcher
	PinsSet bool     // the file says which are pinned, be it none ("pinned": [])
	// MineUnassigned: the shared lists whose unassigned tasks are in My
	// tasks too, spelled as the pins are: a user's own.
	MineUnassigned []string
	Mine           map[string]string // the settings of My tasks: a user's own
	Inbox          map[string]string // the settings of the Inbox: a user's own
	All            map[string]string // the settings of All tasks (the shared registry)
	// Order: the manual order of My tasks, task ids, first to last: a user's
	// own. OrderSet: the file has one (be it
	// empty); without, My tasks starts from the lists' order.
	Order    []string
	OrderSet bool
	Extra    map[string]json.RawMessage
}

// Owners: the users a shared list belongs to ("owners": ["anna"] in its
// entry): who may rename it, delete it and set its settings. None: a list
// from before lists had owners.
func (l *List) Owners() []string { return jsonobj.TextList(l.Extra["owners"]) }

// SetOwners: the list's owners from now (none: no key).
func (l *List) SetOwners(names []string) {
	if len(names) == 0 {
		delete(l.Extra, "owners")
		return
	}
	if l.Extra == nil {
		l.Extra = map[string]json.RawMessage{}
	}
	l.Extra["owners"] = json.RawMessage(strings.ReplaceAll(jsonobj.Text(names), ",", ", "))
}

// Find: the list named name (as the file has it), nil when there is none.
func (r *Registry) Find(name string) *List {
	for _, l := range r.Lists {
		if l.Name == name {
			return l
		}
	}
	return nil
}

// Raw: the value of the registry's top-level key no field holds (a view's
// tabs, mine_tabs and all_tabs), as the file has it; nil when it has none.
// Kept there, an older Zonewiki writes it back as it is (Extra).
func (r *Registry) Raw(key string) json.RawMessage { return r.Extra[key] }

// SetRaw: key's value from now, written as raw is (one item per line, if
// so); nil takes the key out.
func (r *Registry) SetRaw(key string, raw json.RawMessage) {
	if raw == nil {
		delete(r.Extra, key)
		return
	}
	if r.Extra == nil {
		r.Extra = map[string]json.RawMessage{}
	}
	r.Extra[key] = raw
}

// registryKeys: the keys Zonewiki reads; any other is kept as it is. "version"
// (until 2026-11-20 the registry's format, which .zone-format says now) is
// no longer read or written.
var registryKeys = map[string]bool{"version": true, "lists": true, "pinned": true, "mine_unassigned": true, "mine": true, "inbox": true, "all": true, "order": true}

// textMap: an object's members that are text, a number or a bool, as text.
func textMap(raw json.RawMessage) map[string]string {
	o, _ := jsonobj.As[jsonobj.Obj](raw)
	out := map[string]string{}
	for k, v := range o {
		if s, ok := jsonobj.ScalarText(v); ok {
			out[k] = s
		}
	}
	return out
}

// ParseRegistry reads a lists.json, leniently: a value of the wrong kind
// is its default, a list without a name is left out, of two lists with one
// name the first counts; ok false when the text is no JSON object.
//
//zone:complex 21
func ParseRegistry(raw []byte) (*Registry, bool) {
	o, ok := jsonobj.Parse(raw)
	if !ok {
		return nil, false
	}
	r := &Registry{All: textMap(o["all"]), Mine: textMap(o["mine"]), Inbox: textMap(o["inbox"]), PinsSet: o.Has("pinned"), OrderSet: o.Has("order")}
	placed := map[string]bool{}
	for _, id := range jsonobj.TextList(o["order"]) {
		if id = strings.TrimSpace(id); id != "" && !placed[id] {
			r.Order, placed[id] = append(r.Order, id), true
		}
	}
	seen := map[string]bool{}
	for _, lo := range jsonobj.List(o["lists"]) {
		l := &List{Name: listName(lo.Str("name")), Settings: map[string]string{}}
		if l.Name == "" || seen[l.Name] {
			continue
		}
		seen[l.Name] = true
		for k, v := range lo {
			switch s, isText := jsonobj.ScalarText(v); {
			case k == "name":
			case slices.Contains(ListSettings, k) && isText:
				if s != "" {
					l.Settings[k] = s
				}
			case !slices.Contains(ListSettings, k):
				if l.Extra == nil {
					l.Extra = map[string]json.RawMessage{}
				}
				l.Extra[k] = v
			}
		}
		r.Lists = append(r.Lists, l)
	}
	r.Pinned, r.MineUnassigned = listNames(o["pinned"]), listNames(o["mine_unassigned"])
	for k, v := range o {
		if !registryKeys[k] {
			if r.Extra == nil {
				r.Extra = map[string]json.RawMessage{}
			}
			r.Extra[k] = v
		}
	}
	return r, true
}

// listName: a name as a registry keeps it: trimmed, lowercase. What else a
// name may be (one word, no "#") is the server's to say.
func listName(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// listNames: the lists' names a key of the registry holds, each once, in
// order; a value of another kind is none.
func listNames(raw json.RawMessage) (names []string) {
	for _, name := range jsonobj.TextList(raw) {
		if name = listName(name); name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// member appends ,"key":value to an object's text (no comma when first).
func member(b *bytes.Buffer, first *bool, key string, value []byte) {
	if !*first {
		b.WriteString(", ")
	}
	*first = false
	k, _ := jsonobj.MarshalText(key)
	b.Write(k)
	b.WriteString(": ")
	b.Write(value)
}

// textObject: {"k": "v", …} on one line, keys first in order, the rest A–Z,
// then extra's A–Z.
func textObject(order []string, m map[string]string, extra map[string]json.RawMessage, lead ...string) []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	first := true
	for i := 0; i+1 < len(lead); i += 2 {
		v, _ := jsonobj.MarshalText(lead[i+1])
		member(&b, &first, lead[i], v)
	}
	keys := slices.Clone(order)
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if !slices.Contains(order, k) {
			keys = append(keys, k)
		}
	}
	for _, k := range keys {
		if v, ok := m[k]; ok && v != "" {
			text, _ := jsonobj.MarshalText(v)
			member(&b, &first, k, text)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(extra)) {
		member(&b, &first, k, bytes.TrimSpace(extra[k]))
	}
	b.WriteByte('}')
	return b.Bytes()
}

// Encode: the registry's text: each list on a line of its own (so a list
// is added or changed by hand in one line, and a commit shows the list
// that changed), but for its shared set of tabs ("tabs", a tab a line
// below it), the pins, the lists whose unassigned tasks are in My tasks,
// the settings of My tasks, the Inbox and All tasks,
// the order,
// and the keys no field holds, A–Z, each as it is (the views' tabs, a
// user's own tabs of lists, list_tabs, keys Zonewiki doesn't know). What
// is empty has no key.
func (r *Registry) Encode() string {
	var b bytes.Buffer
	b.WriteString("{\n  \"lists\": [")
	n := 0
	for _, l := range r.Lists {
		if n++; n > 1 {
			b.WriteByte(',')
		}
		b.WriteString("\n    ")
		b.Write(l.encode())
	}
	if n > 0 {
		b.WriteString("\n  ")
	}
	b.WriteByte(']')
	if len(r.Pinned) > 0 {
		b.WriteString(",\n  \"pinned\": ")
		b.WriteString(strings.ReplaceAll(jsonobj.Text(r.Pinned), ",", ", "))
	} else if r.PinsSet {
		b.WriteString(",\n  \"pinned\": []")
	}
	if len(r.MineUnassigned) > 0 {
		b.WriteString(",\n  \"mine_unassigned\": ")
		b.WriteString(strings.ReplaceAll(jsonobj.Text(r.MineUnassigned), ",", ", "))
	}
	if len(r.Mine) > 0 {
		b.WriteString(",\n  \"mine\": ")
		b.Write(textObject(ListSettings, r.Mine, nil))
	}
	if len(r.Inbox) > 0 {
		b.WriteString(",\n  \"inbox\": ")
		b.Write(textObject(ListSettings, r.Inbox, nil))
	}
	if len(r.All) > 0 {
		b.WriteString(",\n  \"all\": ")
		b.Write(textObject(ListSettings, r.All, nil))
	}
	if len(r.Order) > 0 {
		b.WriteString(",\n  \"order\": ")
		b.WriteString(jsonobj.Text(r.Order))
	} else if r.OrderSet {
		b.WriteString(",\n  \"order\": []")
	}
	for _, k := range slices.Sorted(maps.Keys(r.Extra)) {
		b.WriteString(",\n  ")
		b.WriteString(jsonobj.Text(k))
		b.WriteString(": ")
		b.Write(bytes.TrimSpace(r.Extra[k]))
	}
	b.WriteString("\n}\n")
	return b.String()
}

// encode: a list's entry, on one line.
func (l *List) encode() []byte { return textObject(ListSettings, l.Settings, l.Extra, "name", l.Name) }

// ListsPath: owner's registry.
func (s *Store) ListsPath(owner Owner) string { return filepath.Join(s.Dir(owner), ListsName) }

// ListsOwner: whose registry rel is (slash-separated, relative to Root,
// as git names it, as FileOwner reads a task file's): the lists.json of
// an owner's _tasks/ folder. False for any other file.
func (s *Store) ListsOwner(rel string) (owner Owner, ok bool) {
	switch dir, found := strings.CutSuffix(rel, "/"+DirName+"/"+ListsName); {
	case rel == DirName+"/"+ListsName:
		return s.ownerOfFolder(nil)
	case found:
		return s.ownerOfFolder(strings.Split(dir, "/"))
	}
	return Owner{}, false
}

// own marks the registry's lists as owner's.
func (r *Registry) own(owner Owner) *Registry {
	for _, l := range r.Lists {
		l.Owner = owner
	}
	return r
}

// ReadLists: owner's registry, for reading: an empty one when
// there is no file or it can't be read.
func (s *Store) ReadLists(owner Owner) *Registry {
	r, _ := s.ReadListsWhole(owner)
	return r
}

// errNoLists: why a reader leaves out a registry, as the log says it.
var errNoLists = errors.New("it can't be read as lists")

// ReadListsWhole: ReadLists, and whether that is what the registry holds:
// false where it is empty because it can't be read, which is logged, true where there is no
// file. For the caller to say only to who sees owner's place.
func (s *Store) ReadListsWhole(owner Owner) (r *Registry, whole bool) {
	r, err := s.ReadListsStrict(owner)
	if errors.Is(err, taskmodel.ErrNoOwner) {
		return &Registry{}, false
	}
	if err != nil {
		s.saidUnread(s.ListsPath(owner), errNoLists)
		return &Registry{}, false
	}
	s.saidUnread(s.ListsPath(owner), nil)
	return r, true
}

// readRegistry: the bytes of owner's registry, through the store (a link
// on the way an error, never "not there"); its text while it is pending
// (WriteListsOf, not landed). The zero Owner's is refused (ErrNoOwner).
func (s *Store) readRegistry(owner Owner) ([]byte, error) {
	if err := owner.Check(); err != nil {
		return nil, err
	}
	rel, err := s.fileRel(s.ListsPath(owner))
	if err != nil {
		return nil, err
	}
	if text, _, ok := s.pendingText(rel); ok {
		return []byte(text), nil
	}
	raw, _, err := s.readAll(context.Background(), rel)
	return raw, err
}

// RegistryStamp: the stamp of owner's registry as the store looks at it
// (storage.Stamp, its String), "" where there is none: a word that is
// another one when the file changed, by hand too, without reading it. The
// error where the store couldn't look (a link on the way, one it can't
// search), never "none". A pending registry's word is another for each
// of its writes, and no stamp (RegistryPending).
func (s *Store) RegistryStamp(owner Owner) (string, error) {
	if rel, err := s.fileRel(s.ListsPath(owner)); err == nil {
		if _, n, ok := s.pendingText(rel); ok {
			return pendingStamp(n), nil
		}
	}
	info, err := s.stat(s.ListsPath(owner))
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return "", nil
	case err != nil:
		return "", err
	}
	return info.At.String(), nil
}

// ReadListsStrict: owner's registry, for a write: a file that is there but
// unusable is ErrCorrupt, never an empty registry (a write would then drop
// every list); the zero Owner is ErrNoOwner.
func (s *Store) ReadListsStrict(owner Owner) (*Registry, error) {
	raw, err := s.readRegistry(owner)
	r := &Registry{}
	switch {
	case errors.Is(err, taskmodel.ErrNoOwner):
		return nil, err
	case errors.Is(err, storage.ErrNotExist):
	case err != nil:
		return nil, ErrCorrupt
	default:
		var ok bool
		if r, ok = ParseRegistry(raw); !ok {
			return nil, ErrCorrupt
		}
	}
	return r.own(owner), nil
}

// WriteListsLocked writes owner's registry for user (whose files owner's
// are, Owners, and who writes there, MayWrite: a user's own registry,
// which holds their pins, is theirs to write wherever they only read);
// returns the paths of the files that changed, for the commit.
func (s *Store) WriteListsLocked(user asker.Asker, owner Owner, r *Registry) ([]string, error) {
	if err := s.WritesLists(user, owner); err != nil {
		return nil, err
	}
	return s.WriteListsOf(owner, r)
}

// WritesLists: why user can't write the registries of owners (each one of
// Owners(user), and MayWrite), nil when they can: what WriteListsLocked
// asks, for a write of several to ask before the first.
func (s *Store) WritesLists(user asker.Asker, owners ...Owner) error {
	if err := checkOwners(owners); err != nil {
		return err
	}
	for _, owner := range owners {
		if !slices.Contains(s.Owners(user), owner) {
			return errors.New("tasks: the lists of " + owner.String() + " in a write by " + user.Name)
		}
	}
	return s.mayWrite(user, owners...)
}

// WriteListsOf writes owner's registry, whoever asks: for what Zonewiki does
// over every owner's files. Returns the paths of the
// files that changed. Pending (pend): the file is written when the write
// lands, with its task files (landTasks) or as it commits the paths
// (CommitFilesLocked); until then the registry's readers read the text
// written (readRegistry), and where it never lands it is dropped at
// Unlock.
func (s *Store) WriteListsOf(owner Owner, r *Registry) ([]string, error) {
	if err := owner.Check(); err != nil {
		return nil, err
	}
	path, text := s.ListsPath(owner), r.Encode()
	rel, err := s.fileRel(path)
	if err != nil {
		return nil, err
	}
	raw, err := s.readRegistry(owner)
	if err == nil && string(raw) == text {
		return nil, nil
	}
	if err := s.pend(path, rel, text, raw); err != nil {
		return nil, err
	}
	return []string{path}, nil
}
