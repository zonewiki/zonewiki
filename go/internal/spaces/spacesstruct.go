// The wiki's spaces (the layer spaces: spaces made, moved and given away,
// groups, sign-up, links, the settings' edits, the naming of a wiki): the
// type Spaces, which holds what the process keeps for them beside the
// wiki's files (the links' and removed users' locks, the hourly caps, a
// measure), and New, which makes it on the wiki's content and news.

package spaces

import (
	"sync"
	"sync/atomic"
	"zonewiki/internal/content"
	"zonewiki/internal/news"
)

// Spaces is a wiki's spaces: what the process keeps for them beside the
// files, on the wiki's content. Made by New, held by Wiki in its field
// Spaces beside the same Content, and handed on as a pointer, never copied: its locks
// are its own. Its methods' receiver is sps.
type Spaces struct {
	// Content: the wiki's pages and tasks (content.Content), the same one
	// Wiki holds as its field Content. Embedded, so its fields and methods are spaces', and the
	// store's and access's through it (sps.Settings(), sps.Sees(…)). None
	// of Spaces' own names is one of theirs (TestNoLayerShadowsWhatItEmbeds),
	// so no sps.X of Spaces' own hides one of theirs.
	*content.Content

	// news: the wiki's news, the same one Wiki holds; a field, not
	// embedded, so that none of its names is promoted through Spaces. Its
	// one use: whether an owner gets an ask's mail (sps.news.Mails in
	// AskToJoin).
	news *news.News

	// closingMu: a Reopen, from its file's lock to its end, and a deletion
	// for good, while it holds its locks, one at a time: a Reopen takes the
	// task lock with the settings lock held shared, a deletion the settings
	// lock with the task lock held. Taken after the page lock, before every
	// other.
	closingMu sync.Mutex

	// linksMu with the file lock: one change of the welcome links at a
	// time, the server's and a command's (changeLinks).
	linksMu sync.Mutex
	// SpacesLogReads counts SpacesChanges' reads of the spaces log (a
	// test's measure).
	SpacesLogReads atomic.Int64
	// SignupsByClient, SignupsInAll: the mails sent for sign-ups in the last
	// hour, per client and in all (signupsPerClient, signupsPerHour).
	SignupsByClient, SignupsInAll *hourlyCap
	// ResetsByClient: the asks for a reset link by mail in the last hour,
	// per client (resetsPerClient; forgot.go, forgotweb.go).
	ResetsByClient *hourlyCap
	// removedMu with the file lock: one change of the removed users' file
	// at a time, the server's and a command's.
	removedMu sync.Mutex
	// linksMade: the welcome links each admin made in the last hour, at
	// most LinksPerHour.
	linksMade *hourlyCap
}

// Asks for a reset link by mail a client makes in an hour, at most,
// whoever they name (Spaces.ResetsByClient, in memory: a restart forgets):
// so one visitor can't spend the wiki's hourly cap (resetsPerWikiHour in
// forgotweb.go) and keep every user's link back.
const resetsPerClient = 5

// New: the spaces of the wiki whose content is cn and news nw,
// keeping nothing yet but their hourly caps, each empty.
func New(cn *content.Content, nw *news.News) *Spaces {
	return &Spaces{
		Content:         cn,
		news:            nw,
		SignupsByClient: newHourlyCap(signupsPerClient),
		SignupsInAll:    newHourlyCap(signupsPerHour),
		ResetsByClient:  newHourlyCap(resetsPerClient),
		linksMade:       newHourlyCap(LinksPerHour),
	}
}
