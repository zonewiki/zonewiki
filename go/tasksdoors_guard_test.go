package main

// tasksForDoors: the names declared at package tasks' top that the doors
// (web, mcp, main, wikitest, and every other package not below tasks but
// the wiki and content) may name as tasks.X. They are the 5 names the wiki
// forwarded to them as wiki.X (contentnames.go's tasks part, gone since
// Wiki holds its Tasks as a named field): the types a door is handed or
// reads, and the error a door tells apart. Tasks' methods and fields
// aren't listed: a door reaches them on the wiki's own Tasks
// (wk.Tasks.X), as it reached them as wk.X before.
var tasksForDoors = []string{
	// Types a door is handed by the wiki's tasks, or reads.
	"APITask", "AssignedBefore", "Imported", "Look", "Own", "Recurrence",
	// The errors a door tells apart (ErrListsChanged, ErrListMoveInPart: the
	// dialog says it from a code, landingRefusals).
	"ErrListMoveInPart", "ErrListsChanged", "OwnNotKept",
}

// tasksNotForDoors: the rest of package tasks' exported top-level names,
// which only the wiki and content (and tasks' own code and tests, and the
// layers beside tasks as tasksForLayers says) may name.
var tasksNotForDoors = []string{
	// The constructor, its hooks and the type: a door that made a Tasks of
	// its own (tasks.New, or &tasks.Tasks{}) would have its own task mark
	// and caches beside the wiki's, and its writes wouldn't tell the wiki
	// (tasks.New doesn't refuse hooks left out). A door uses the wiki's,
	// wk.Tasks, without naming its type.
	"New", "Hooks", "Tasks",
	// How long the mark follows a commit of task files: set by tests.
	"TaskMarkDelay",
	// What a task holds and its history, as the layers beside read them.
	"Comment", "HistoryEntry", "TaskRecord", "TaskWrite",
	// Pure functions of a task's text, for search, news and the wiki.
	"LastActivity", "MentionedNames", "SharedText", "TaskSearchText", "UnlistedTaskFiles",
	// What a tag's rename makes of the tabs and settings that name it: in
	// the rename's own check and landing alone (content's RenameTagOp).
	"TagSettings",
	// The wiki's messages about lists and assignees.
	"MsgListGeneralMoveNotOwner", "MsgListGeneralNotOwner", "MsgListPlaceTaken",
	"MsgTaskAssigneeNotInGroup", "MsgTaskAssigneeReads", "MsgTaskNoInbox",
	// The tasks-checked mark's lines, a commit per store.
	"TasksCheckedMark", "TasksMarkHeads",
}

// tasksForLayers: what search, news and spaces, which work on the same
// Content's tasks beside the wiki, may name of package tasks beside
// tasksForDoors, in their code and tests; each a name of tasksNotForDoors.
var tasksForLayers = map[string][]string{
	// The task records the index reads, and the texts it indexes.
	"internal/search": {"TaskRecord", "SharedText", "TaskSearchText"},
	// The writes a tell follows, and whom a task's text names.
	"internal/news": {"TaskWrite", "MentionedNames"},
	// The tasks-checked mark read and written per repo (design-6c section 8).
}

// tasksForLayerTests: what the tests of search, news and spaces may name
// of package tasks besides: the hooks their test wikis hand content.New
// (as NewWiki does), the mark's delay they shorten, and the values of a
// task they check.
var tasksForLayerTests = []string{"Hooks", "TaskMarkDelay", "TaskWrite", "TaskRecord", "Comment", "HistoryEntry"}
