package main

// sharedForDoors: the names declared at package shared's top that the
// doors (web, mcp, main, wikitest, and every other package not below
// shared) may name as shared.X. They are the 27 names the wiki forwarded
// to them as wiki.X (contentnames.go, gone since Wiki holds its Shared as
// a named field), and the two folders the start sets. Shared's methods and
// fields aren't listed: a door reaches them on the wiki's own Shared
// (wk.Shared.X), as it reached them as wk.X before.
var sharedForDoors = []string{
	// Types a door is handed or hands the wiki: the request (who asks, on
	// which client), a move's question, a page handed on, a doc of Help, a
	// mention, when a user saw a page, an upload's ticket and what was
	// seen of it, the watch file.
	"AskError", "Handed", "HelpDoc", "PageMention", "Req", "SeenAt", "UploadSeen", "UploadTicket", "Watched",
	// The page writes' lock held: a door takes it (wk.Shared.WithPagesLocked)
	// and hands the value to its handlers and tools (writesPages, the
	// tools' Write), which hand it on to what writes pages (tasks'
	// RestoreTasksOp, ImportTasksOp), a parameter of each.
	"PagesHeld",
	// The upload tickets' limits and prefix.
	"TicketLifetime", "TicketPrefix", "TicketsPerUser",
	// Pure functions: a question's yes and its digest, the docs and the
	// manual, the public files and their stamp, a folder's key and a
	// list's follow key, a file's time.
	"ConfirmValue", "ConfirmedDigest", "SplitConfirm", "DocsRoot", "HelpNameRE", "ManualPages", "ManualTopics", "ReadDoc",
	"FindPublic", "PublicFiles", "PublicStamp", "FolderKey", "InFolder", "ListFollowKey", "ModTime",
	// The folders the start and help's command set, and the browser code
	// built in, which the web's file tests swap (variables, which the wiki
	// never forwarded).
	"PublicDir", "DocsDir", "BuiltInPublic",
}

// sharedNotForDoors: the rest of package shared's exported top-level
// names, which only the layers sharedForLayers names (and shared's own
// code and tests) may name.
var sharedNotForDoors = []string{
	// The constructor and the type: a door that made a Shared of its own
	// (shared.New, or &shared.Shared{}) would have its own page writes'
	// lock (WithPagesLocked), upload tickets and watches beside the wiki's, so its
	// writes would race the wiki's under no common lock. A door uses the
	// wiki's, wk.Shared, without naming its type.
	"New", "Shared",
	// A landing's writes, files and places, as pages, tasks and content
	// land them: what goes before the writes, a file, one place's files,
	// what lands in one place, a list's pins apart.
	"FileLand", "FileWrites", "PinsApart", "PlaceFiles", "PlaceLanding", "TheirPlace",
	// The uploads and writes below the doors: a name with no file, two
	// files of the same bytes, a write refused for a cause not known, a
	// landing of task files across stores made in part (not saved).
	"ErrNoUpload", "ErrTasksMadeInPart", "PendingUnknown", "SameUploadBytes",
	// The watch file read, an ask to join a space kept in it, Updates'
	// mark read and its undo, a commit of one's own.
	"ReadWatched", "SpaceAsk", "MarkReadUndo", "OwnChange",
	// How long what failed waits for its next try.
	"RetryWait",
	// Words for a row of people, and the refusals' and questions' words
	// that pages, tasks, content and spaces say and their tests compare.
	"PeopleNamed", "MsgListsMadeInPart", "MsgListsNotSaved", "MsgMoveAskGain", "MsgMoveAskKept", "MsgMoveAskKeptMany",
	"MsgMoveAskSame", "MsgMovePages", "MsgNoList", "MsgPeopleCount", "MsgRenamePageUnreadable", "MsgRenamePagesUnlisted",
	// Zonewiki's public folder found beside a binary: shared's own tests.
	"PublicNear",
}

// sharedForLayers: what a layer above shared, below the doors, may name
// of shared beside sharedForDoors, by its folder, in its code and tests;
// each name is on sharedNotForDoors. Content makes the wiki's Shared
// (content.New), reads the watch file and lands files; pages and tasks
// are built on it (they embed the type) and land their writes through it;
// spaces says the moves' questions and keeps the asks to join; news puts
// back Updates' mark read; the wiki holds the Shared as its field; the
// format re-keys the watch files, Updates' mark read and the asks in
// them among (reformat's watch.go).
var sharedForLayers = map[string][]string{
	"internal/content":  {"New", "Shared", "FileLand", "FileWrites", "MsgRenamePageUnreadable", "MsgRenamePagesUnlisted", "ReadWatched"},
	"internal/news":     {"MarkReadUndo", "OwnChange"},
	"internal/reformat": {"MarkReadUndo", "SpaceAsk"},
	"internal/pages":    {"Shared", "ErrNoUpload", "FileLand", "FileWrites", "PendingUnknown", "RetryWait", "SameUploadBytes", "TheirPlace"},
	"internal/spaces": {"MsgMoveAskGain", "MsgMoveAskKept", "MsgMoveAskKeptMany", "MsgMoveAskSame", "MsgMovePages",
		"MsgPeopleCount", "PeopleNamed", "SpaceAsk"},
	"internal/tasks": {"Shared", "ErrTasksMadeInPart", "FileLand", "FileWrites", "MsgListsNotSaved", "MsgNoList", "MsgRenamePageUnreadable",
		"MsgRenamePagesUnlisted", "PendingUnknown", "PinsApart", "PlaceFiles", "PlaceLanding", "SameUploadBytes"},
	"internal/wiki": {"Shared", "MsgNoList", "RetryWait"},
}

// sharedForLayerTests: what a layer's tests may name of shared beside
// sharedForLayers, by its folder: pages' and tasks' tests make a Shared of
// their own test store (shared.New), as content.New does, and tasks'
// compare a message.
var sharedForLayerTests = map[string][]string{
	"internal/pages": {"New"},
	"internal/tasks": {"New", "MsgListsMadeInPart"},
}
