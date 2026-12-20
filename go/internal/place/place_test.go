// What a place's folders and patterns are, as spelled: whether a path is in
// a user's or a space's folder, a task owner's folder and back, and the
// patterns that spell a kept folder's path.

package place_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// The patterns that spell a kept folder's path, as their source reads.
func TestTheKeptFoldersPatterns(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		re   *regexp.Regexp
		want string
	}{
		{"OwnUploadRE", place.OwnUploadRE, `(?:https?://[^\s()<>"'/]+)?/(?:(spaces/(?:~[a-z0-9-]+(?:/[a-z0-9-]+)?|[a-z0-9-]+))/)?_assets/([^\s()"'<>/]+)`},
		{"SpacedUploadRE", place.SpacedUploadRE, `(\]\()((?:/(?:spaces/(?:~[a-z0-9-]+(?:/[a-z0-9-]+)?|[a-z0-9-]+)/)?|(?:\.{1,2}/)*)_assets/(?:[^\n<>"()\]]|\([^\n<>"()\]]*\))*?\.[A-Za-z0-9]{1,8})(\))`},
		{"QuicknoteRE", place.QuicknoteRE, `^(?:spaces/~/[a-z0-9-]+/)?(\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2})_(.+)$`},
	} {
		if got := c.re.String(); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if got := place.OneStore.UploadFolderGlobs(); !slices.Equal(got, []string{"_assets", "spaces/*/_assets", "_tasks/files/*/_assets", "spaces/*/_tasks/files/*/_assets",
		"spaces/~/*/_assets", "spaces/~/*/_tasks/files/*/_assets", "spaces/~/*/*/_assets", "spaces/~/*/*/_tasks/files/*/_assets"}) {
		t.Errorf("the uploads' folders: %q", got)
	}
}

// Whether a path is in a user's or a group's folder: its first name spaces
// and its second's first letter, as spelled (who folds case or cleans the
// path does so first). IsQuicknote and NoteTaskCommit ask for a user's
// folder, NotYours and NotYoursFolder for a group's, of the path in lower
// case.
func TestAPathIsInTheUsersOrTheGroupsFolder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		p             string
		users, groups bool
	}{
		{"spaces/~/alice/x", true, false},
		{"spaces/~/alice", true, false},
		{"spaces/~", false, false}, // the users' folder: no user's
		{"spaces/~/", false, false},
		{"spaces/~alice/x", false, false}, // where a user's folder was before it had spaces/~/: nobody's
		{"spaces/~alice", false, false},
		{"spaces", false, false},
		{"spaces/", false, false},
		{"spaces/dev/x", false, true},
		{"spaces/dev", false, true},
		{"spaces/alice/x", false, true}, // a group's name, whatever user has it too
		{"spacesx/~alice", false, false},
		{"Spaces/~/alice", false, false},
		{"SPACES/x", false, false},
		{"spaceſ/x", false, false},
		{"", false, false},
		{"/spaces/~/alice", false, false},
		{"x/spaces/~/alice", false, false},
		{"notes/~alice", false, false},
		{"private/alice/x", false, false},
		{"groups/dev/x", false, false},
		{"_tasks/tasks.json", false, false},
	} {
		if got := place.OneStore.InUserFolder(c.p); got != c.users {
			t.Errorf("InUserFolder(%q): %v", c.p, got)
		}
		if got := place.OneStore.InSpaceFolder(c.p); got != c.groups {
			t.Errorf("InSpaceFolder(%q): %v", c.p, got)
		}
		// NoteTaskCommit's test of a user's task file.
		for _, f := range []string{c.p, c.p + "/_tasks/tasks.json"} {
			if got, want := place.OneStore.InUserFolder(f) && strings.Contains(f, "/_tasks/"), strings.HasPrefix(f, "spaces/~/") && !strings.HasPrefix(f, "spaces/~//") && strings.Contains(f, "/_tasks/"); got != want {
				t.Errorf("a user's task file %q: %v, want %v", f, got, want)
			}
		}
	}
}

// The task store's folders, as Zonewiki tells it (OwnerFolder, FolderOwner),
// for each folder the store's own TestFileOwner asks about.
func TestTheTaskStoresFolders(t *testing.T) {
	t.Parallel()
	for owner, want := range map[string]string{"": "", "alice": "spaces/~/alice", "@dev": "spaces/dev", "@": "spaces/~/@", "@@dev": "spaces/@dev", "alice/journal": "spaces/~/alice/journal"} {
		if got := place.OneStore.OwnerFolder(taskmodel.ParseOwner(owner)); got != want {
			t.Errorf("OwnerFolder(%q): %q, want %q", owner, got, want)
		}
	}
	// The zero Owner (a field never set) is filed in no one's folder, never
	// the wiki's top, the shared tasks' (seen failing before OwnerFolder
	// asked Check).
	if got := place.OneStore.OwnerFolder(taskmodel.Owner{}); got != place.NoOwnersFolder {
		t.Errorf("OwnerFolder of the zero owner: %q, want %q", got, place.NoOwnersFolder)
	}
	for _, c := range []struct {
		folder string
		owner  string // read back as taskmodel.ParseOwner; none (the zero Owner) where not ok
		ok     bool
	}{
		{"spaces/~/alice", "alice", true},
		{"spaces/dev", "@dev", true},
		{"spaces/alice", "@alice", true},
		{"spaces/~/@dev", "", false},
		{"spaces/~", "", false},
		{"notes/x", "", false},
		{"spaces/", "", false},
		{"spaces", "", false},
		{"Spaces/~/alice", "", false},
		{"spaces/~/alice/sub", "alice/sub", true}, // her private space sub's, file or not (OwnerPlace asks)
		{"spaces/~/alice/sub/x", "", false},
		{"private/alice", "", false},
		{"groups/dev", "", false},
	} {
		want := taskmodel.Owner{} // a folder no owner's is no one's, never the shared owner's
		if c.ok {
			want = taskmodel.ParseOwner(c.owner)
		}
		if owner, ok := place.OneStore.FolderOwner(c.folder); owner != want || ok != c.ok {
			t.Errorf("FolderOwner(%q): %q %v, want %q %v", c.folder, owner, ok, want, c.ok)
		}
	}
}

// FolderOwner reads back exactly spaces/~/<user>/<space>, as spelled: no
// other case, no deeper folder, no space named index, nothing around "..".
func TestFolderOwnerReadsAPrivateSpaceBack(t *testing.T) {
	t.Parallel()
	for folder, want := range map[string]taskmodel.Owner{
		"spaces/~/alice/journal": taskmodel.PrivateSpaceOwner("alice", "journal"),
		"spaces/~/bob/plans-2":   taskmodel.PrivateSpaceOwner("bob", "plans-2"),
	} {
		if got, ok := place.OneStore.FolderOwner(folder); got != want || !ok {
			t.Errorf("FolderOwner(%q): %q %v", folder, got, ok)
		}
	}
	for _, folder := range []string{
		"spaces/~/alice/a/b", "spaces/~/Alice/journal", "spaces/~/alice/Journal", "spaces/~/alice/index",
		"spaces/~/alice/..", "spaces/~/alice/../bob", "spaces/~/../alice/journal", "spaces/~/alice//journal",
		"spaces/~/alice/journal/", "spaces/~/alice/", "spaces/~/@dev/journal", "spaces/~/_visitor/journal",
		"spaces/~/alice/_tasks", "spaces/~/alice/.zone", "spaces/~alice/journal", "spaces/dev/journal",
	} {
		if got, ok := place.OneStore.FolderOwner(folder); ok {
			t.Errorf("FolderOwner(%q): %q", folder, got)
		}
	}
}

// The guide's history is the main space's; a space's is its own.
func TestGuidePastIsMainSpace(t *testing.T) {
	t.Parallel()
	if got := (place.Place{Kind: place.OfGuide}).SpaceOfPast(); got != place.Everyone() {
		t.Errorf("the guide's: %+v", got)
	}
	dev := place.Place{Kind: place.OfSpace, Name: "dev"}
	if got := dev.SpaceOfPast(); got != dev {
		t.Errorf("dev's: %+v", got)
	}
}

// UploadIn: a file directly in a folder of UploadFolderGlobs, part by
// part, each "*" asked of starOK and never one with a "~" (which only the
// users' folder is), whatever starOK says; its name handed back unjudged.
func TestUploadInMatchesTheUploadsFolders(t *testing.T) {
	t.Parallel()
	notTilde := func(part string) bool { return part != "" }
	for rel, name := range map[string]string{"_assets/x.png": "x.png", "spaces/dev/_assets/.tmp": ".tmp", "_tasks/files/t1/_assets/f": "f",
		"spaces/dev/_tasks/files/t1/_assets/g": "g", "spaces/~/alice/_assets/a": "a", "spaces/~/alice/_tasks/files/t/_assets/b": "b",
		"spaces/~/alice/notes/_assets/n": "n", "spaces/~/alice/journal/_tasks/files/t/_assets/c": "c"} {
		if got, ok := place.OneStore.UploadIn(rel, notTilde); !ok || got != name {
			t.Errorf("%s: %q, %v; want %q", rel, got, ok, name)
		}
	}
	for _, rel := range []string{"x.png", "_assets", "notes/_assets/x", "spaces/~/_assets/x", "_assets/sub/x", "spaces/dev/_tasks/files/_assets/x",
		"spaces/~/alice/a/b/_assets/x", "_ASSETS/x", "spaces/~/~bob/_assets/x", "spaces/a~b/_assets/x"} {
		if got, ok := place.OneStore.UploadIn(rel, notTilde); ok {
			t.Errorf("%s: %q taken", rel, got)
		}
	}
}

// Only the shared owner's tasks are kept at the wiki's top (""): an owner
// OwnerFolder can't place goes to no one's folder, never the shared one.
// Seen failing with Owner.User planted to refuse "@" (SpaceOwner("")).
func TestOnlyTheSharedOwnerIsFiledAtTheTop(t *testing.T) {
	for _, o := range []taskmodel.Owner{{}, taskmodel.SpaceOwner(""), taskmodel.UserOwner("@"), taskmodel.ParseOwner("a/b/c"), taskmodel.ParseOwner("/x"),
		taskmodel.UserOwner("alice"), taskmodel.SpaceOwner("dev"), taskmodel.PrivateSpaceOwner("alice", "journal")} {
		if place.OneStore.OwnerFolder(o) == "" {
			t.Errorf("%q is filed with the shared tasks", o)
		}
	}
	if place.OneStore.OwnerFolder(taskmodel.SharedOwner()) != "" {
		t.Errorf("the shared tasks are filed in %q", place.OneStore.OwnerFolder(taskmodel.SharedOwner()))
	}
}

// SpacedUploadRE's matches end at their own link's ")": a link with a
// query, a fragment, no extension or a "(title)" leaves the next link on
// the line to be matched alone (review 6a4, findings 1 and 2); a name's
// own parentheses that close in it are part of it.
func TestSpacedUploadMatchesStayInTheirLink(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][]string{
		"[p](_assets/a.pdf?v=1) [b](_assets/c.pdf) [d](_assets/e f.pdf)":   {"_assets/c.pdf", "_assets/e f.pdf"},
		"[a](_assets/notes) and [b](_assets/y z.pdf)":                      {"_assets/y z.pdf"},
		"[a](_assets/x.pdf#p=1) [b](/_assets/c d.pdf)":                     {"/_assets/c d.pdf"},
		"[x](_assets/a.png (v1.2))":                                        nil,
		"[p](_assets/a.pdf#page=3) and [b](_assets/c d.pdf)":               {"_assets/c d.pdf"},
		"[d](../_assets/My Deck (1).pdf) [e](/spaces/dev/_assets/a b.pdf)": {"../_assets/My Deck (1).pdf", "/spaces/dev/_assets/a b.pdf"},
		"[a](/_assets/x.pdf#p) [b](/_assets/c d.pdf)":                      {"/_assets/c d.pdf"},
	} {
		var got []string
		for _, m := range place.SpacedUploadRE.FindAllStringSubmatch(in, -1) {
			got = append(got, m[2])
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// SpacedUploadLinks takes past SpacedUploadRE a target whose name has a
// "]", a parenthesis that doesn't close or a title after it, where a file
// of that name is there, never across the next "](" (review 6a4 round 2,
// finding 1); a name no file has is none.
func TestSpacedUploadLinksTakeANameOnlyWhereItsFileIs(t *testing.T) {
	t.Parallel()
	there := map[string]bool{"/spaces/dev/_assets/Scan [2] copy.pdf": true, "/spaces/dev/_assets/smile :) b.png": true,
		"/spaces/dev/_assets/p q.pdf": true, "_assets/a (1 b.pdf": true, "_assets/r ].pdf": true, "_assets/x y.pdf": true}
	exists := func(t string) bool { return there[t] }
	targets := func(in string, exists func(string) bool) []string {
		var got []string
		for _, l := range place.SpacedUploadLinks(in, exists) {
			if in[l.Open:l.Start] != "](" {
				t.Errorf("%q: a link opened at %d by %q", in, l.Open, in[l.Open:l.Start])
			}
			got = append(got, in[l.Start:l.End])
		}
		return got
	}
	for in, want := range map[string][]string{
		"[a](/spaces/dev/_assets/Scan [2] copy.pdf) [z](/_assets/z z.pdf)": {"/spaces/dev/_assets/Scan [2] copy.pdf", "/_assets/z z.pdf"},
		"[e](/spaces/dev/_assets/smile :) b.png)":                          {"/spaces/dev/_assets/smile :) b.png"},
		"[t](/spaces/dev/_assets/p q.pdf (v1))":                            {"/spaces/dev/_assets/p q.pdf"},
		"[b](_assets/a (1 b.pdf) [r](_assets/r ].pdf)":                     {"_assets/a (1 b.pdf", "_assets/r ].pdf"},
		"[c](_assets/x y.pdf (title))":                                     {"_assets/x y.pdf"},
		"[a](/spaces/dev/_assets/Scan [3] copy.pdf)":                       nil,
	} {
		if got := targets(in, exists); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
		if got := targets(in, nil); slices.Contains(got, "/spaces/dev/_assets/Scan [2] copy.pdf") {
			t.Errorf("%q without exists: %q", in, got)
		}
	}
	// Every file there: still each link alone (round 1's lines), and no
	// name read past a line's end, a quote or an angle bracket.
	all := func(string) bool { return true }
	for in, want := range map[string][]string{
		"[p](_assets/a.pdf?v=1) [b](_assets/c.pdf) [d](_assets/e f.pdf)": {"_assets/c.pdf", "_assets/e f.pdf"},
		"[a](_assets/notes) and [b](_assets/y z.pdf)":                    {"_assets/y z.pdf"},
		"[a](_assets/x.pdf#p=1) [b](/_assets/c d.pdf)":                   {"/_assets/c d.pdf"},
		// A name ends at a line's end, a quote or an angle bracket.
		"[a](_assets/x y\nz.pdf)": nil, "[a](_assets/x y\"z.pdf)": nil, "[a](_assets/x y<z.pdf)": nil,
	} {
		if got := targets(in, all); !slices.Equal(got, want) {
			t.Errorf("%q, every file there: %q, want %q", in, got, want)
		}
	}
}

// A long line after a "](" asks exists only of targets a file's name can
// be, at most 1024 bytes past the folder, so a page of many words costs
// a bounded number of looks per link, never one per word of the line
// (review 6a4 round 3).
func TestSpacedUploadLinksAskOnlyOfNamesAFileCanHave(t *testing.T) {
	t.Parallel()
	asked := 0
	exists := func(string) bool { asked++; return false }
	line := "[a](/_assets/" + strings.Repeat("x.pdf ", 20000) + ")"
	if got := place.SpacedUploadLinks(line, exists); len(got) != 0 {
		t.Errorf("links %v", got)
	}
	if asked > 1024/2 {
		t.Errorf("exists asked %d times", asked)
	}
	long := "[a](/_assets/" + strings.Repeat("y", 1000) + " z.pdf)"
	if got := place.SpacedUploadLinks(long, func(string) bool { return true }); len(got) != 1 {
		t.Errorf("a name of 1006 bytes: %v", got)
	}
}

// One rule for a task's id: a task's files' folder in an uploads' glob
// (UploadIn) is one TaskFolderRE takes, in both layouts, so the store
// holds no files under an id no task's folder can have ("_t", "-t").
func TestTaskIDRuleIsTheUploadFolders(t *testing.T) {
	t.Parallel()
	anyPart := func(string) bool { return true }
	for _, l := range []place.StoreLayout{place.OneStore, place.SpaceStores} {
		top := l.MainFolder()
		if top != "" {
			top += "/"
		}
		for id, want := range map[string]bool{"t1": true, "0b6e-4f_x": true, "T": true, "_t": false, "-t": false, "": false} {
			rel := top + place.TaskFilesDir + "/" + id + "/_assets/x.png"
			if _, got := l.UploadIn(rel, anyPart); got != want {
				t.Errorf("%v: UploadIn(%q) = %v, want %v", l, rel, got, want)
			}
			if got := place.TaskFolderRE.MatchString(id); got != want {
				t.Errorf("TaskFolderRE(%q) = %v, want %v", id, got, want)
			}
		}
		// A space's folder named like an id is no task's: the rule is the task folder's alone.
		if l == place.OneStore {
			if _, ok := l.UploadIn("spaces/-dev/_assets/x.png", anyPart); !ok {
				t.Error("a space's folder held to a task id's rule")
			}
		}
	}
}
