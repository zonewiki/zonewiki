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
	"zonewiki/internal/oplog"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
)

// News is a wiki's news: what the process keeps for it beside the files,
// on the wiki's content. Made by New, held by Wiki in its field News
// beside the same Content, and handed on as a pointer, never copied: its locks are its
// own. Its methods' receiver is nw; a method of another type that reaches
// it takes nw *News first (changesSince(w, nw, user, slug); a caller above
// hands it wk.News).
// Open to spaces, whose New is handed the wiki's.
//
//zone:door spaces
type News struct {
	// Content: the wiki's pages and tasks (content.Content), the same one
	// Wiki holds as its field Content. Embedded, so its fields and methods are news's, and the
	// store's and access's through it (nw.Cfg, nw.CanSee(…)). None of
	// News's own names is one of theirs (TestNoLayerShadowsWhatItEmbeds), so
	// no nw.X of News's own hides one of theirs.
	*content.Content

	// digestState: .zone/digest.json, user → digestSent. Lost with Zonewiki's
	// folder, the next morning's mail tells of the last day. by is nil until
	// the file was read; said: what the log has of one that can't be.
	digestState struct {
		sync.Mutex
		dir  string
		by   map[string]digestSent
		said oplog.Said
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
	// wakeWritten: what .zone/wake holds, as this Zonewiki last left it ("":
	// no file), so a minute that changes nothing writes nothing.
	wakeWritten struct {
		sync.Mutex
		dir, line string
		known     bool
	}
}

// Hooks: what the wiki's start and content tell news, each once: calling one
// again would tell a commit's mentions or a task's mail again, or wake the
// morning's mail. So New hands them to who makes the news alone (the wiki,
// which keeps them to itself) and News has no such methods: a door can't
// call them. A door tells through TellPage.
// Open to spaces' tests, whose wiki is made as NewWiki makes the wiki's.
//
//zone:door spaces_test
type Hooks struct {
	// TellCommit: what a commit made tells (tellCommit).
	TellCommit func(store.Commit)
	// KickDigests: the morning mails' loop looks again now (kickDigests).
	KickDigests func()
	// TaskWritten: what the writes of tasks tell (taskWritten).
	TaskWritten func(...tasks.TaskWrite)
	// Kicked: whether a kick waits, taking it; for tests (kicked).
	Kicked func() bool
}

// New: the news of the wiki whose content is cn, keeping nothing yet but
// the channel its mails' loop is kicked by, and its hooks.
// Only the wiki makes its one: a second would have a morning mail's state
// and a kick of its own, so it could send the morning mail again.
// Open to spaces' tests, whose wiki is made as NewWiki makes the wiki's.
//
//zone:door spaces_test
func New(cn *content.Content) (*News, Hooks) {
	nw := &News{
		Content:    cn,
		digestKick: make(chan struct{}, 1),
	}
	return nw, Hooks{TellCommit: nw.tellCommit, KickDigests: nw.kickDigests, TaskWritten: nw.taskWritten, Kicked: nw.kicked}
}
