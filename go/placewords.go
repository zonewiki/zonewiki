// How a place is said and shown (docs/spec/security.md, The permission
// model): who sees it, in words; what it is called (Private, a group's
// name, search's in:); the mark a page there carries (🔒, 👥) and what the
// mark says; the crumb, the label and the home text of its folder; and how
// the templates and the browser's code are told it, which draw the marks
// themselves. Each of these tells the kinds of place apart, so in the
// server's Go code they are said here, beside place.go and membership.go,
// and nowhere else: elsewhere code asks the place (place.shared, personal,
// forMembers, folder, home, uploads in place.go; own, sees, theirs, within
// in membership.go) or calls one of these, and a place's kind is read in
// these three files alone. A kind added or changed is changed here, in the
// templates and the browser's code,
// which draw what markedAs tells them, and wherever kinds are told apart
// without a place (a path's first folder, a task's owner, newFrom's ?from=
// read back by its "group:"; access_guard_test.go says what it doesn't
// see).
//
// This file only says and shows: who may write stays access.go's, where the
// kept folders are place.go's and who is in a place membership.go's. Of the
// guards in access_guard_test.go only the kind guard leaves this file out;
// the others hold it as any other file.
package main

import (
	"strings"
	"zonewiki/internal/textsearch"
)

// placeWho: who sees what is kept at p, in words: "everyone who uses this
// wiki", "@dev (anna, bo)", "only alice", "nobody".
func (wk *Wiki) placeWho(p place) said {
	switch p.kind {
	case ofEveryone:
		return msgPlaceWhoEveryone.with()
	case ofUser:
		return msgPlaceWhoUser.with(p.name)
	case ofGroup:
		if seers := wk.placeSeers(p); len(seers) > 0 {
			return msgPlaceWhoGroup.with(p.name, namesOr(seers, 8))
		}
		return msgPlaceWhoGroup.with(p.name, msgPlaceWhoNobody.with())
	}
	return msgPlaceWhoNobody.with()
}

// pageSeenBy: a line saying who sees the page slug, when it isn't everyone
// ("" for a shared page): what an assistant must know before it quotes the
// page elsewhere, or links to it from a page more people read.
func (wk *Wiki) pageSeenBy(slug string) string {
	switch p := wk.placeOf(slug); p.kind {
	case ofUser:
		return "\nseen by: only " + p.name + " (a private page, in " + p.folder() + "/)"
	case ofGroup:
		return "\nseen by: the group @" + p.name + " only (" + strings.TrimSuffix(strings.TrimSuffix(wk.groupWho(p.name), " sees"), " see") +
			"; its folder is " + p.folder() + "/). Not for a page or task outside the group"
	}
	return ""
}

// whoOpens: who can open an upload of owner, in words for a tool's answer:
// everyone for the shared ones, no one for a place that keeps none (no
// one's: uploadPath refuses it before anything is said).
func whoOpens(owner place) string {
	switch owner.kind {
	case ofEveryone:
		return "everyone who uses the wiki can open it"
	case ofUser:
		return "private: only " + owner.name + " can open it"
	case ofGroup:
		return "the group's: only who is in @" + owner.name + " can open it"
	case ofTask:
		return "the task's: who sees the task can open it"
	}
	return "no one can open it"
}

// placeName: a place as in: names it: everyone, private (a user's own) or
// the group's name; "" for no one's.
func placeName(p place) string {
	switch p.kind {
	case ofEveryone:
		return textsearch.PlaceEveryone
	case ofUser:
		return textsearch.PlacePrivate
	case ofGroup:
		return p.name
	}
	return ""
}

// placeIcon: the sign of a place that isn't everyone's, as a page, a task
// or a search result carries it: 🔒 a user's own, 👥 a group's; "" for any
// other.
func placeIcon(p place) string {
	switch p.kind {
	case ofUser:
		return "🔒"
	case ofGroup:
		return "👥"
	}
	return ""
}

// placeMark: the mark a page in a place that isn't everyone's carries beside
// its name, and what it says: 🔒 for the user's own private page, 👥 and
// the group for a group's ("@dev: anna, bo and carol see this page"; a large
// group is said by its number).
func (wk *Wiki) placeMark(p place) (icon, title string) {
	switch p.kind {
	case ofUser:
		return "🔒", "Private: only you see this page"
	case ofGroup:
		return "👥", "@" + p.name + ": " + wk.groupWho(p.name) + " this page"
	}
	return "", ""
}

// groupTitle: what the 👥 beside the title of a group's page says ("" for
// any other page).
func (wk *Wiki) groupTitle(slug string) string {
	if p := wk.placeOf(slug); p.kind == ofGroup {
		_, title := wk.placeMark(p)
		return title
	}
	return ""
}

// markedAs: a place as the templates and the browser's code are told it,
// which draw its mark themselves (the page view, the page list, the page
// menu, a link to a new page): private for a user's own (🔒), group the
// group's name for a group's (👥, and its home's link); neither for
// everyone's, a task's or no one's.
func markedAs(p place) (private bool, group string) {
	switch p.kind {
	case ofUser:
		return true, ""
	case ofGroup:
		return false, p.name
	}
	return false, ""
}

// newFrom: how a link to a new page says where it was (?from=…, read back
// by newFromRE in private.go): "private" on one of the user's private
// pages, "group:<name>" on a group's.
func newFrom(source place) string {
	if g := source.group(); g != "" {
		return "group:" + g
	}
	return "private"
}

// linkMark: the class and title of a link to a page kept at p that not
// every reader of the page it is on sees (render.go wikilinker): a group's
// names the group; any other is private to whoever sees it.
func linkMark(p place) (class, title string) {
	if p.kind == ofGroup {
		return "wikilink wikilink-group", ` title="Links to a page of @` + p.name + `: others see plain text"`
	}
	return "wikilink wikilink-private", ` title="Links to a private page: others see plain text"`
}

// folderLabel: the folder dir, p's folder or one inside it, as it is named
// to whoever's place it is (a search result's line, the folders a note can
// be filed in): "🔒 Private" and "🔒 Private/notes" in a user's own, "👥
// dev" and "👥 dev/specs" in a group's; dir as it is anywhere else.
func folderLabel(p place, dir string) string {
	switch p.kind {
	case ofUser:
		return "🔒 Private" + strings.TrimPrefix(dir, p.folder())
	case ofGroup:
		return "👥 " + p.name + strings.TrimPrefix(dir, p.folder())
	}
	return dir
}

// crumb is a breadcrumb's step: a label and, unless it is where you are, a link.
type crumb struct{ Label, Href string }

// placeCrumb: the first crumb of a page kept at p, in its folder, for user
// (buildBreadcrumb): the place itself, leading to its home, where it is
// theirs: "🔒 Private" in their own, "👥 dev" in a group's they see. ok
// false anywhere else: the page's folders are crumbs as in the wiki.
func (wk *Wiki) placeCrumb(p place, user asker) (crumb, bool) {
	switch {
	case p.own(wk, user):
		return crumb{"🔒 Private", "/private"}, true
	case p.kind == ofGroup && p.sees(wk, user):
		return crumb{"👥 " + p.name, groupHomeURL(p.name)}, true
	}
	return crumb{}, false
}

// homeText: what a place's home page (place.home) holds when Zonewiki
// makes it: a user's private home's text, a group's (which asks what the
// group is for), and for any other a heading alone.
func homeText(p place) string {
	switch p.kind {
	case ofUser:
		return privateHomeText
	case ofGroup:
		return groupHomeText(p.name)
	}
	return "# Home\n\n"
}
