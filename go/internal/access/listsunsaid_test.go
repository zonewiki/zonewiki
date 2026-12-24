package access

// Which texts name a list that sharing mode hides (ListsUnsaid).

import (
	"testing"
	"zonewiki/internal/store/storetest"
)

// listsUnsaidAccess: alice, in dev, with the lists of main and dev; board
// is shown in both, plans hidden in dev alone.
func listsUnsaidAccess(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, nil)
	putTestFile(t, ac, "main/_tasks/lists.json", `{"lists": [{"name": "board"}, {"name": "hr"}, {"name": "plans"}, {"name": "layoffs", "noshare": "1"}, {"name": "hr.layoffs", "noshare": "1"}, {"name": "q4"}, {"name": "q4?", "noshare": "1"}, {"name": "crew.", "noshare": "1"}, {"name": "q5", "noshare": "1"}, {"name": "q5:"}, {"name": "q5)"}, {"name": "q6"}, {"name": "q6?"}]}`+"\n")
	putTestFile(t, ac, "dev/_tasks/lists.json", `{"lists": [{"name": "board"}, {"name": "crew"}, {"name": "plans", "noshare": "1"}]}`+"\n")
	configAccessTake(t, ac, storetest.EntriesUser("alice", "groups = dev\n")+storetest.EntriesUser("bob", ""))
	return ac
}

// A text is told only where each list it names is one its reader sees and
// none of that name is hidden: a name of no list now (renamed, deleted) or
// of one they don't see can't be told.
func TestListsUnsaidInSharingMode(t *testing.T) {
	t.Parallel()
	ac := listsUnsaidAccess(t)
	alice, off := ac.ListsUnsaid(AsUser("alice"), true).Text, ac.ListsUnsaid(AsUser("alice"), false).Text
	for text, want := range map[string]bool{
		"Update main/plan":                    false,
		"Heading # 2":                         false,
		"Create list #board":                  false,
		"Pin list #Board first":               false,
		"Change tasks (#board, #hr).":         false,
		"see /tasks?list=dev/crew":            false,
		"[[tasks: list=board]]":               false,
		"Create list #layoffs":                true,
		"Create list #LAYOFFS":                true,
		"Create list #hr.layoffs":             true,  // not the shown hr
		"Pin list #hr.":                       false, // a sentence's end
		"Create list #q4":                     false,
		"Create list #q4?":                    true, // a list of its own, not the shown q4
		"Create list #crew.":                  true,
		"Create list #crew.: why":             true,
		"(see #q4?).":                         true,
		"Create list #?":                      true,
		"Create list #q5: why":                true, // the hidden q5, not the shown "q5:"
		"Change tasks (#board, #q5)":          true,
		"(#q5).":                              true,
		"Create list #q6?":                    false,
		"(see #q6?).":                         false,
		"Rename list #board to #layoffs":      true,
		"Rename list #gone to #board":         true,
		"Create list #plans":                  true, // hidden in dev
		"Undo 1234567: Delete list #layoffs":  true,
		"see /tasks?list=layoffs":             true,
		"see /tasks?a=1&list=dev%2Fplans":     true,
		"[[tasks: view=board list=layoffs]]":  true,
		"%23layoffs":                          true,
		"Update main/plan: #board, #layoffs.": true,
	} {
		if got := alice(text); got != want {
			t.Errorf("%q is unsaid: %v, want %v", text, got, want)
		}
		if off(text) {
			t.Errorf("%q is unsaid out of sharing mode", text)
		}
	}
	if !ac.ListsUnsaid(AsUser("bob"), true).Text("Create list #crew") {
		t.Error("bob is told of a list of dev in sharing mode")
	}
}

// A list of a space whose tasks its reader doesn't see is none they are
// told, also where the task store gives them that space's registry.
func TestListsUnsaidOfASpaceUnseen(t *testing.T) {
	t.Parallel()
	ac := listsUnsaidAccess(t)
	groups := ac.TaskFiles.Groups
	ac.TaskFiles.Groups = func(user Asker) []string { return append(groups(user), "dev") }
	if unsaid := ac.ListsUnsaid(AsUser("bob"), true).Text; !unsaid("Create list #crew") || unsaid("Create list #hr") {
		t.Error("bob is told of dev's list, or not of main's")
	}
}

// Where a registry of its reader's can't be read, which of its lists are
// hidden can't be told: every list is.
func TestListsUnsaidWithARegistryUnread(t *testing.T) {
	t.Parallel()
	ac := listsUnsaidAccess(t)
	putTestFile(t, ac, "dev/_tasks/lists.json", "{not a registry")
	unsaid := ac.ListsUnsaid(AsUser("alice"), true).Text
	if !unsaid("Create list #board") || unsaid("Update main/plan") {
		t.Error("a list is named while a registry can't be read, or a text that names none isn't told")
	}
	if ac.ListsUnsaid(AsUser("alice"), false).Text("Create list #board") {
		t.Error("out of sharing mode a list isn't named")
	}
}
