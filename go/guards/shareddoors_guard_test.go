package guards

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
	// ImportTasksOp), a parameter of each.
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

// sharedForLayers: what a layer above shared, below the doors, may name
// of shared beside sharedForDoors, by its folder, in its code and tests.
// Content makes the wiki's Shared
// (content.New), reads the watch file and lands files; pages and tasks
// are built on it (they embed the type) and land their writes through it;
// spaces says the moves' questions and keeps the asks to join; news puts
// back Updates' mark read; the wiki holds the Shared as its field; the
// format re-keys the watch files, Updates' mark read and the asks in
// them among (reformat's watch.go).
var sharedForLayers = map[string][]string{
	"internal/content": {"New", "Shared", "FileLand", "FileWrites", "MsgRenamePageUnreadable", "MsgRenamePagesUnlisted", "ReadWatched"},
	"internal/news":    {"MarkReadUndo", "OwnChange"},
	"internal/pages":   {"Shared", "ErrNoUpload", "FileLand", "FileWrites", "PendingUnknown", "RetryWait", "SameUploadBytes", "TheirPlace"},
	"internal/spaces": {
		"MsgPeopleCount", "SpaceAsk"},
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
