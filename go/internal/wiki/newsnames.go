// News's names the packages above the wiki read through it: the web, the
// tools (mcp) and main name them wiki.X. News is package news
// (go/internal/news), which Wiki embeds beside content and search; its
// methods come by promotion. The wiki's own code names package news. Each
// name here is used above the wiki (TestTheWikisForwardedNamesAreUsedAbove).

package wiki

import "zonewiki/internal/news"

// News's types (package news).
type (
	// ShownMention: package news's ShownMention.
	ShownMention = news.ShownMention
	// ShownWatched: package news's ShownWatched.
	ShownWatched = news.ShownWatched
	// TellGroup: package news's TellGroup.
	TellGroup = news.TellGroup
	// TellRefusedError: package news's TellRefusedError.
	TellRefusedError = news.TellRefusedError
	// WatchedItem: package news's WatchedItem.
	WatchedItem = news.WatchedItem
)

// News's errors (package news).
var (
	// ErrTellNobodyElse: package news's ErrTellNobodyElse.
	ErrTellNobodyElse = news.ErrTellNobodyElse
	// ErrTellNoneNamed: package news's ErrTellNoneNamed.
	ErrTellNoneNamed = news.ErrTellNoneNamed
)

// News's constants (package news).
const (
	// WatchedHref: package news's WatchedHref.
	WatchedHref = news.WatchedHref
)

// News's functions (package news).
var (
	// TellNote: package news's TellNote.
	TellNote = news.TellNote
)
