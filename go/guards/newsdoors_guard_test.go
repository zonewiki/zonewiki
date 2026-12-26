package guards

// newsForDoors: the names declared at package news' top that the doors
// (web, mcp, main, wikitest, search, and every other package not below
// news but the wiki) may name as news.X. They are the 9 names the wiki
// forwarded to them as wiki.X (newsnames.go, gone since Wiki holds its News
// as a named field), each used by a door: the types a door is handed or
// shows, the errors a door tells apart, the watched changes' address and
// a note told as a transfer writes it. News' methods and fields aren't
// listed: a door reaches them on the wiki's own News (wk.News.X), as it
// reached them as wk.X before.
var newsForDoors = []string{
	// Types a door is handed by the wiki's news, or shows.
	"ShownMention", "ShownWatched", "TellGroup", "TellRefusedError", "WatchedItem",
	// Errors a door tells apart, the watched changes' address.
	"ErrTellNobodyElse", "ErrTellNoneNamed", "WatchedHref",
	// A note as a tell says it (transferstate.go).
	"TellNote",
}

// newsForSpaces: what package spaces, which is above news and handed the
// wiki's News in spaces.New, may name of news beside newsForDoors: the
// type of that News, and the mail footer its ask's mail ends with. Its
// tests may name news.New and Hooks too: their wiki (spaceshelpers_test.go) is made
// as NewWiki makes the wiki's.
var newsForSpaces = []string{"News", "MailFooter"}

// newsForSpacesTests: what spaces' tests may name of news beside
// newsForSpaces: news.New and the Hooks it returns, as their wiki is made
// as NewWiki makes the wiki's.
var newsForSpacesTests = []string{"New", "Hooks"}
