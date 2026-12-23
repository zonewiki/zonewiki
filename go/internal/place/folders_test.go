package place_test

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// foldersTableJSON: what every folder method answers for the probes
// (design-R7 section 2).
//
//go:embed testdata/folders.json
var foldersTableJSON []byte

type foldersRow struct {
	Fn     string          `json:"fn"`
	In     []string        `json:"in"`
	Spaces json.RawMessage `json:"spaces"`
}

type foldersTable struct {
	About string       `json:"about"`
	Rows  []foldersRow `json:"rows"`
}

// foldersKinds: a place's kind as the table spells it, "kind|name|space".
var foldersKinds = map[string]place.PlaceKind{
	"noone": place.OfNoOne, "everyone": place.OfEveryone, "user": place.OfUser,
	"space": place.OfSpace, "task": place.OfTask, "guide": place.OfGuide,
}

func foldersPlace(t *testing.T, s string) place.Place {
	t.Helper()
	parts := strings.Split(s, "|")
	kind, ok := foldersKinds[parts[0]]
	if len(parts) != 3 || !ok {
		t.Fatalf("a place %q: want kind|name|space", s)
	}
	return place.Place{Kind: kind, Name: parts[1], Space: parts[2]}
}

// foldersStarOK: a part an uploads' glob's "*" takes in the table (the
// wiki's own is pagefiles.UploadFolderPart, above place).
func foldersStarOK(part string) bool {
	return part != "" && !strings.HasPrefix(part, "_") && !strings.HasPrefix(part, ".")
}

// foldersAnswer: what the function row.Fn answers for row.In, as
// JSON; false where the table names no function.
func foldersAnswer(t *testing.T, row foldersRow) (json.RawMessage, bool) {
	t.Helper()
	in := func(i int) string {
		if i >= len(row.In) {
			t.Fatalf("%s %q: too few inputs", row.Fn, row.In)
		}
		return row.In[i]
	}
	var out []any
	switch row.Fn {
	case "MainFolder":
		out = []any{place.MainFolder()}
	case "UploadFolderGlobs":
		out = []any{place.UploadFolderGlobs()}
	case "MainHolds":
		out = []any{place.MainHolds(in(0))}
	case "InUserFolder":
		out = []any{place.InUserFolder(in(0))}
	case "InSpaceFolder":
		out = []any{place.InSpaceFolder(in(0))}
	case "UserMarkPlaced":
		out = []any{place.UserMarkPlaced(in(0))}
	case "NamesKeptDir":
		out = []any{place.NamesKeptDir(in(0))}
	case "FolderNames":
		out = []any{place.FolderNames(in(0))}
	case "QuicknoteRE":
		out = []any{place.QuicknoteRE().FindStringSubmatch(in(0))}
	case "UploadIn":
		name, ok := place.UploadIn(in(0), foldersStarOK)
		out = []any{name, ok}
	case "SpaceFolder":
		out = []any{place.SpaceFolder(in(0))}
	case "UserFolder":
		out = []any{place.UserFolder(in(0))}
	case "AddressedFolder":
		f, ok := place.AddressedFolder(in(0))
		out = []any{f, ok}
	case "PrivateSpaceFolder":
		f, ok := place.PrivateSpaceFolder(in(0), in(1))
		out = []any{f, ok}
	case "PrivateStoresFolder":
		f, ok := place.PrivateStoresFolder(in(0))
		out = []any{f, ok}
	case "UsersFolder":
		f, ok := place.UsersFolder()
		out = []any{f, ok}
	case "Folder":
		f, ok := foldersPlace(t, in(0)).Folder()
		out = []any{f, ok}
	case "LinkedFolder":
		out = []any{foldersPlace(t, in(0)).LinkedFolder()}
	case "Home":
		out = []any{foldersPlace(t, in(0)).Home()}
	case "Uploads":
		f, ok := foldersPlace(t, in(0)).Uploads()
		out = []any{f, ok}
	case "Lists":
		out = []any{foldersPlace(t, in(0)).Lists(foldersPlace(t, in(1)))}
	case "OwnerFolder":
		out = []any{place.OwnerFolder(taskmodel.ParseOwner(in(0)))}
	case "TaskFilesFolder":
		f, ok := place.TaskFilesFolder(taskmodel.ParseOwner(in(0)), in(1))
		out = []any{f, ok}
	case "FolderOwner":
		o, ok := place.FolderOwner(in(0))
		out = []any{o.String(), ok}
	default:
		return nil, false
	}
	return foldersJSON(t, out), true
}

func foldersJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSpace(b.Bytes())
}

func foldersReadTable(t *testing.T) foldersTable {
	t.Helper()
	var table foldersTable
	if err := json.Unmarshal(foldersTableJSON, &table); err != nil {
		t.Fatal(err)
	}
	return table
}

// foldersCompact: the recorded answer as foldersJSON writes one.
func foldersCompact(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("a recorded answer %s: %v", raw, err)
	}
	return string(foldersJSON(t, v))
}

// Every folder method answers each probe as the table records it (as
// design-R7 section 2 says); and every method is probed.
func TestFoldersAnswerAsTheTableRecords(t *testing.T) {
	t.Parallel()
	table := foldersReadTable(t)
	probed := map[string]int{}
	for _, row := range table.Rows {
		got, ok := foldersAnswer(t, row)
		if !ok {
			t.Fatalf("the table names %q, no method", row.Fn)
		}
		if row.Spaces == nil {
			t.Fatalf("%s %q: no answer recorded", row.Fn, row.In)
		}
		if want := foldersCompact(t, row.Spaces); string(got) != want {
			t.Errorf("%s %q: %s; want %s", row.Fn, row.In, got, want)
		}
		probed[row.Fn]++
	}
	for _, fn := range []string{"MainFolder", "UploadFolderGlobs", "MainHolds", "InUserFolder",
		"InSpaceFolder", "UserMarkPlaced", "NamesKeptDir", "QuicknoteRE", "UploadIn", "SpaceFolder", "UserFolder",
		"AddressedFolder", "PrivateSpaceFolder", "Folder", "LinkedFolder", "Home", "Uploads", "Lists", "OwnerFolder",
		"TaskFilesFolder", "FolderOwner", "PrivateStoresFolder", "UsersFolder", "FolderNames"} {
		if probed[fn] == 0 {
			t.Errorf("the table probes no %s", fn)
		}
	}
}

// Under SpaceStores an owner's folder is its space's store key, which
// FolderOwner reads back as that owner; a place's folder is the key of
// the store StoreOf finds below it; and a folder FolderOwner reads is the
// folder OwnerFolder gives its owner.
func TestFoldersUnderSpaceStoresAreStoreKeys(t *testing.T) {
	t.Parallel()
	isKey := func(f string) bool {
		key, _, ok := place.StoreOf(f + "/x")
		return ok && key == f
	}
	owners, kept := 0, 0
	for _, row := range foldersReadTable(t).Rows {
		switch row.Fn {
		case "OwnerFolder":
			o := taskmodel.ParseOwner(row.In[0])
			f := place.OwnerFolder(o)
			if f == place.NoOwnersFolder {
				continue
			}
			owners++
			if back, ok := place.FolderOwner(f); !ok || back != o || !isKey(f) {
				t.Errorf("owner %q: folder %q, read back as %q, %v (a store's key: %v)", o, f, back, ok, isKey(f))
			}
		case "Folder":
			p := foldersPlace(t, row.In[0])
			if f, ok := p.Folder(); ok {
				kept++
				if !isKey(f) {
					t.Errorf("%+v: folder %q is no store's key", p, f)
				}
				// A user's or a made space's folder is never main's key:
				// that would read their pages as everyone's.
				if (p.Kind == place.OfSpace || p.Kind == place.OfUser) && f == place.MainFolder() {
					t.Errorf("%+v: folder %q, the main space's", p, f)
				}
			}
		case "AddressedFolder", "PrivateSpaceFolder":
			var f string
			var ok bool
			if row.Fn == "AddressedFolder" {
				f, ok = place.AddressedFolder(row.In[0])
			} else {
				f, ok = place.PrivateSpaceFolder(row.In[0], row.In[1])
			}
			if ok && (!isKey(f) || f == place.MainFolder()) {
				t.Errorf("%s %q: %q with ok, which is no space's store key", row.Fn, row.In, f)
			}
		case "FolderOwner":
			if o, ok := place.FolderOwner(row.In[0]); ok && place.OwnerFolder(o) != row.In[0] {
				t.Errorf("folder %q: owner %q, whose folder is %q", row.In[0], o, place.OwnerFolder(o))
			}
		}
	}
	if owners < 4 || kept < 4 {
		t.Errorf("only %d owners and %d places have a folder: the probes miss the cases", owners, kept)
	}
	if f := place.NoOwnersFolder; isKey(f) {
		t.Errorf("the no one's folder %q is a store's key", f)
	}
}

// A space's folder names its place; main's, and one that is no space's, none.
func TestSpaceAt(t *testing.T) {
	for folder, want := range map[string]place.Place{
		"dev":             {Kind: place.OfSpace, Name: "dev"},
		"~/alice/home":    {Kind: place.OfUser, Name: "alice"},
		"~/alice/journal": {Kind: place.OfUser, Name: "alice", Space: "journal"},
		"main":            {}, "": {}, "~/alice": {}, "dev/x": {},
	} {
		if p, ok := place.SpaceAt(folder); p != want || ok != (want != place.Place{}) {
			t.Errorf("%q: %+v, %v", folder, p, ok)
		}
	}
}
