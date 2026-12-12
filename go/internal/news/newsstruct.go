// The wiki's news (package news, the layer between content and the wiki:
// watching, mentions, what is told and mailed): the type News, which holds
// what the process keeps for it beside the wiki's files (the morning mail's
// state, its loop's kick, what .zone/wake holds), and New, which makes it
// on the wiki's content.

package news

import (
	"sync"
	"sync/atomic"
	"zonewiki/internal/content"
)

// News is a wiki's news: what the process keeps for it beside the files,
// on the wiki's content. Made by New, embedded in Wiki beside the same
// Content, and handed on as a pointer, never copied: its locks are its
// own. Its methods' receiver is nw; a method of another type that reaches
// it takes nw *News first (changesSince(w, nw, user, slug); a caller above
// hands it wk.News).
type News struct {
	// Content: the wiki's pages and tasks (content.Content), the same one
	// Wiki embeds. Embedded, so its fields and methods are news's, and the
	// store's and access's through it (nw.Cfg, nw.CanSee(…)). None of
	// News's own names is one of theirs (TestNewsShadowsNothingBelow), so
	// from Wiki each is reached as it was.
	*content.Content

	// digestState: .zone/digest.json, user → digestSent. Lost with Zonewiki's
	// folder, the next morning's mail tells of the last day.
	digestState struct {
		sync.Mutex
		dir string
		by  map[string]digestSent
	}
	// DigestsRunning: the morning's mails are being made or sent: Zonewiki
	// doesn't exit for being idle meanwhile (idleLongEnough).
	DigestsRunning atomic.Bool
	// DigestsSent: told when a run of the morning's mails looked into
	// someone, so that a Zonewiki nobody asked counts its minute to sleep
	// from then (the web's idle exit, exitWhenIdle). Set once, where main
	// makes the web's server (New), before the mails' loop starts
	// (StartDigests); nil where no server was made, as in most tests:
	// then no one is told.
	DigestsSent func()
	// digestKick: the loop looks again now instead of within the minute: the
	// settings changed (an address was confirmed, the wiki's timezone set).
	digestKick chan struct{}
	// mentionsOwed: the pages whose mentions a commit's tell couldn't read
	// (oweMention), told at the next commit's (tellOwedMentions).
	mentionsOwed struct {
		sync.Mutex
		of []owedMention
	}
	// wakeWritten: what .zone/wake holds, as this Zonewiki last left it ("":
	// no file), so a minute that changes nothing writes nothing.
	wakeWritten struct {
		sync.Mutex
		dir, line string
		known     bool
	}
}

// New: the news of the wiki whose content is cn, keeping nothing yet but
// the channel its mails' loop is kicked by.
func New(cn *content.Content) *News {
	return &News{
		Content:    cn,
		digestKick: make(chan struct{}, 1),
	}
}
