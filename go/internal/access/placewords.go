// How a place is said and shown (docs/spec/security.md, The permission
// model): who sees it, in words; what it is called (Private, a group's
// name, search's in:); the mark a page there carries (🔒, 👥) and what the
// mark says; the crumb, the label and the home text of its folder; and how
// the templates and the browser's code are told it, which draw the marks
// themselves. Each of these tells the kinds of place apart, so in the
// server's Go code they are said here, beside place.go and membership.go,
// and nowhere else: elsewhere code asks the place (Place.Shared, Personal,
// ForMembers, Folder, home, uploads in place.go; Own, Sees, Theirs, Within
// in membership.go) or calls one of these, and a place's kind is read in
// these three files alone. A kind added or changed is changed here, in the
// templates and the browser's code,
// which draw what MarkedAs tells them, and wherever kinds are told apart
// without a place (a path's first folder, a task's owner, NewFrom's ?from=
// read back by its "group:"; access_guard_test.go says what it doesn't
// see).
//
// This file only says and shows: who may write stays access.go's, where the
// kept folders are place.go's and who is in a place membership.go's. Of the
// guards in access_guard_test.go only the kind guard leaves this file out;
// the others hold it as any other file.

package access

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/said"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

// PlaceWho: who sees what is kept at p, in words: "everyone who uses this
// wiki" (the main space while its everyone is in it), "the space Wiki
// (anna, bo)" (the main space without), "@dev (anna, bo)", "only alice",
// "nobody".
func (ac *Access) PlaceWho(p place.Place) said.Said {
	switch p.Kind {
	case place.OfEveryone:
		if ac.everyoneIn(p) {
			return msgPlaceWhoEveryone.With()
		}
		if seers := ac.PlaceSeers(p); len(seers) > 0 {
			return msgPlaceWhoMain.With(ac.mainTitle(), NamesOr(seers, 8))
		}
		return msgPlaceWhoMain.With(ac.mainTitle(), MsgPlaceWhoNobody.With())
	case place.OfGuide:
		return msgPlaceWhoGuide.With()
	case place.OfUser:
		return msgPlaceWhoUser.With(p.Name)
	case place.OfSpace:
		if seers := ac.PlaceSeers(p); len(seers) > 0 {
			return msgPlaceWhoGroup.With(p.Name, NamesOr(seers, 8))
		}
		return msgPlaceWhoGroup.With(p.Name, MsgPlaceWhoNobody.With())
	}
	return MsgPlaceWhoNobody.With()
}

// SpaceWords: a space as a move's question names it (MoveQuestion) and
// Move to space… offers it: its title (a made space's own, else its name; the main
// space's where its file sets one, else "the main space"; a private
// space's, the personal one among them (privateTitle); the wiki's guide, whose fixed list is said as who reads
// and who writes it), and its member list as written, each
// entry once ("@family and bob", "everyone"; more than eight by their
// number), without a verb and with one ("@dev sees", "@family and bob
// see"). Read from the place's member list, whatever it says, so the main
// space is said by its list too. It asks no one, and a private space's
// title is its user's alone: who asks has asked who sees p (MoveQuestion).
func (ac *Access) SpaceWords(p place.Place) (title, list, sees fmt.Stringer) {
	switch p.Kind {
	case place.OfEveryone:
		title = tasksyntax.MsgSpaceMain.With()
		if t := ac.mainTitle(); t != people.MainSpaceTitle {
			title = tasksyntax.NameList(t)
		}
	case place.OfUser:
		title = tasksyntax.NameList(ac.privateTitle(p))
	case place.OfSpace:
		title = tasksyntax.NameList(p.Name)
		if sp, ok := ac.Space(p.Name); ok && sp.Title != "" {
			title = tasksyntax.NameList(sp.Title)
		}
	case place.OfGuide:
		// A fixed list, everyone:reads, admins:writes: said as what it is.
		return msgSpaceGuide.With(), msgGuideList.With(), msgGuideSees.With()
	default:
		title = MsgPlaceWhoNobody.With()
	}
	l, _ := ac.Members(p)
	list, sees = ListWords(l)
	return title, list, sees
}

// ListWords: a member list as written, each entry once, and with a verb:
// SpaceWords' list and sees, of a place's list or of one typed (Move to space…).
func ListWords(l people.MemberList) (list, sees fmt.Stringer) {
	var entries []string
	for _, e := range l.Entries() {
		if w := e.Word(); w != "" && !slices.Contains(entries, w) {
			entries = append(entries, w)
		}
	}
	switch {
	case len(entries) == 0:
		list = MsgPlaceWhoNobody.With()
	case len(entries) > 8:
		return msgSpaceEntries.With(len(entries)), msgListSee.With(msgSpaceEntries.With(len(entries)))
	default:
		list = NamesAnd(entries)
	}
	if len(entries) > 1 {
		return list, msgListSee.With(list)
	}
	return list, msgListSees.With(list)
}

// whoReadsWrites: the member list of p, a space, as its mark says it where
// an entry of it reads: who reads and who writes, each entry once with its
// highest role, those that own among who writes ("everyone reads, @hr
// writes"; more than eight of a role by their number); ok false where no
// entry reads, which WhoSees says.
func (ac *Access) whoReadsWrites(p place.Place) (string, bool) {
	l, _ := ac.Members(p)
	roles := map[string]people.SpaceRole{}
	var order []string
	for _, e := range l.Entries() {
		w := e.Word()
		if _, seen := roles[w]; !seen && w != "" {
			order = append(order, w)
		}
		roles[w] = max(roles[w], e.Role())
	}
	var readers, writers []string
	for _, w := range order {
		if roles[w] == people.SpaceReads {
			readers = append(readers, w)
		} else {
			writers = append(writers, w)
		}
	}
	if len(readers) == 0 {
		return "", false
	}
	out := roleSaid(readers, true)
	if len(writers) > 0 {
		out += ", " + roleSaid(writers, false)
	}
	return out, true
}

// roleSaid: entries with their verb, reads where they read, else
// writes; more than eight by their number.
func roleSaid(entries []string, reads bool) string {
	var who fmt.Stringer = NamesAnd(entries)
	if len(entries) > 8 {
		who = msgSpaceEntries.With(len(entries))
	}
	switch {
	case reads && len(entries) > 1:
		return msgListRead.With(who).String()
	case reads:
		return msgListReads.With(who).String()
	case len(entries) > 1:
		return msgListWrite.With(who).String()
	}
	return msgListWrites.With(who).String()
}

// WhoSees: who sees what is kept at p, by its member list (PlaceSeers), as
// a sentence's start: "anna, bo and carol see", "anna sees", "14 people
// see" for more than eight, "nobody sees".
func (ac *Access) WhoSees(p place.Place) string {
	return whoSee(ac.PlaceSeers(p), 8)
}

// whoSee: who as a sentence's start, by name up to most of them, by their
// number past it.
func whoSee(who []string, most int) string {
	switch {
	case len(who) == 0:
		return "nobody sees"
	case len(who) == 1:
		return who[0] + " sees"
	case len(who) > most:
		return store.Itoa(len(who)) + " people see"
	}
	return NamesAnd(who).String() + " see"
}

// markNames: the most people a page's mark names (the row above its
// title, short enough for a phone's line); more are said by their number,
// their names in the mark's tip, at most markTipNames of them.
const (
	markNames    = 3
	markTipNames = 20
)

// markTip: the names behind a mark that says who by their number, as its
// tip shows them: "anna, bo, carol and dana", the first markTipNames
// "and 80 others" where that leaves out more than one; "" for a mark that
// names them itself.
func markTip(who []string) string {
	switch {
	case len(who) <= markNames:
		return ""
	case len(who) > markTipNames+1:
		return msgNamesAndOthers.With(strings.Join(who[:markTipNames], ", "), len(who)-markTipNames).String()
	}
	return NamesAnd(who).String()
}

// everyoneIn: the main space p takes in everyone who uses the wiki: its
// list has everyone in it.
func (ac *Access) everyoneIn(p place.Place) bool {
	list, _ := ac.Members(p)
	return slices.ContainsFunc(list.Entries(), people.MemberEntry.Anyone)
}

// SpaceLabel: what the space p is called where it is offered among others
// (a menu, a choice): its title (SpaceTitle) and, for a made space whose
// title isn't its name, the name too ("The garden (garden)"). A title is
// anyone's to give, the name its own: two spaces of one title are told
// apart, and one made to look like another is seen for what it is. It asks
// no one: a door asks what its user is told of it (SpaceLabelTo).
func (ac *Access) SpaceLabel(p place.Place) string {
	title := ac.SpaceTitle(p)
	if p.Kind == place.OfSpace && title != p.Name {
		return title + " (" + p.Name + ")"
	}
	return title
}

// OfferedTitle: what Move to space… calls the space p, one of user's, beside
// its question: its title as the questions say it (SpaceWords), a made
// space's with its name (SpaceLabel), a private space's as user's menus
// have it (MarkLabel) and its sign (PlaceSign), so two spaces of one title
// are told apart; sign "" for the others, whose title says who they are.
func (ac *Access) OfferedTitle(p place.Place, user Asker) (title, sign string) {
	switch p.Kind {
	case place.OfSpace:
		return ac.SpaceLabel(p), ""
	case place.OfUser:
		return ac.MarkLabel(p, user), PlaceSign(p)
	}
	words, _, _ := ac.SpaceWords(p)
	return words.String(), ""
}

// MainLabel: what a menu that offers the main space beside others (a
// list's or a page's For, search's Where) calls it, for user: its title
// where one is set and user is in it, as Move to space… says it (OfferedTitle),
// else "The main space".
// Open to the doors: the main space's name for a menu, its title only to who
// is in it.
//
//zone:door
func (ac *Access) MainLabel(user Asker) string {
	if t := ac.SpaceTitleTo(place.Everyone(), user); t != "" && t != people.MainSpaceTitle {
		return t
	}
	return "The main space"
}

// goneSaid: why no one writes the tasks of p, a private space without its
// file (SpaceGoneIn), in the words making a list there says of a private
// space its user hasn't (newListOwner): only its user is ever told, and
// the words don't tell a removed space from one never made.
func goneSaid(p place.Place) said.Said { return MsgListNoPrivateSpace.With(p.Space) }

// SpaceTitle: what the space p is called on the screen: the main space's
// title (Wiki by default), a made space's (its name by default), a
// private space's (privateTitle: the personal space's Private by default); "" for
// any other place.
// Open to the doors: a space's title, for who is known to see it; anyone
// else is told SpaceTitleTo's.
//
//zone:door
func (ac *Access) SpaceTitle(p place.Place) string { return spaceTitleIn(ac.Settings(), p) }

// spaceTitleIn: SpaceTitle under the settings s.
func spaceTitleIn(s *people.Settings, p place.Place) string {
	switch p.Kind {
	case place.OfEveryone:
		return mainTitleIn(s)
	case place.OfSpace:
		if sp, ok := spaceIn(s, p.Name); ok {
			return sp.Title
		}
		return p.Name
	case place.OfUser:
		return privateTitleIn(s, p)
	}
	return ""
}

// privateTitle: what the private space p, a user's place, is called: the
// personal space (Space "") by HomeTitle, Private until its user gives it
// a title, another by its file's title (its
// name where it has none, or no file is read). The one title of a user's
// place, for SpaceTitle and the words that carry no Wiki (FolderLabel),
// so a private space is called as the personal one is. A title, never a
// key: what names the space is its name.
func (ac *Access) privateTitle(p place.Place) string { return privateTitleIn(ac.Settings(), p) }

// privateTitleIn: privateTitle under the settings s.
func privateTitleIn(s *people.Settings, p place.Place) string {
	if p.Space == "" {
		return s.Spaces().HomeTitle(p.Name)
	}
	if k := s.Spaces().PrivateKept(p.Name, p.Space); k != nil && k.Broken == "" && k.Title != "" {
		return k.Title
	}
	return p.Space
}

// privateWord: the word for what only its user sees, whatever their personal
// space is called: the row above its pages (pageMark), search's Where.
const privateWord = "Private"

// MarkLabel: what the space p is called in a page's mark, its crumb and
// the menus, for user: its title (SpaceTitle), and where that is also the
// title of another space user is in (the main one, a made or a private one,
// the personal space among them) its name too ("The garden
// (garden)", "Private (work)", the personal space's "Private (home)"), as
// a title is anyone's to give and a space
// made to look like another is seen for what it is; and where it is
// another's title and name (namedLabel), so no two show one label. A private
// space besides the personal one that is titled Private has its name
// whatever the personal space is called: search's Where and the row above a
// page of the personal space say Private by themselves (privateWord). A space
// they aren't in counts for nothing, the main one too: the name added
// would tell them its title. A private space that isn't user's is among none
// of theirs, and is compared with none.
// Open to the doors: the label of a space on a page or in a menu of the
// asker's.
//
//zone:door
func (ac *Access) MarkLabel(p place.Place, user Asker) string {
	label := ac.SpaceTitle(p)
	if p.Kind != place.OfSpace && (p.Kind != place.OfUser || !ac.Sees(p, user)) {
		return label
	}
	others := append(ac.SpacePlaces(user), ac.PrivatePlaces(user)...)
	asMain := ac.Sees(place.Everyone(), user) && strings.EqualFold(label, ac.mainTitle())
	asPrivate := p.Kind == place.OfUser && p.Space != "" && strings.EqualFold(label, privateWord)
	if !asMain && !asPrivate && !slices.ContainsFunc(others, func(q place.Place) bool {
		return q != p && (strings.EqualFold(label, ac.SpaceTitle(q)) || strings.EqualFold(label, ac.namedLabel(q)))
	}) {
		return label
	}
	return ac.namedLabel(p)
}

// namedLabel: the space p's title with its name, as MarkLabel says it where
// the title alone is another's, or another's title and name ("X (b)"): a
// made space's SpaceLabel, a private space's "title (name)", the name of
// the personal space being its folder's (place.HomeSpaceName).
func (ac *Access) namedLabel(p place.Place) string {
	if p.Kind == place.OfUser {
		return ac.SpaceTitle(p) + " (" + cmp.Or(p.Space, place.HomeSpaceName) + ")"
	}
	return ac.SpaceLabel(p)
}

// HomeURL: where the home of the space p is opened: the main space's /,
// the personal space's /private, a made space's /groups/<name>, another
// private space's home page (its home).
// Open to the doors: a link's address, made of the place alone.
//
//zone:door
func (ac *Access) HomeURL(p place.Place) string {
	switch {
	case p.Kind == place.OfSpace:
		return GroupHomeURL(p.Name)
	case p.Kind == place.OfUser && p.Space == "":
		return "/private"
	case p.Kind == place.OfUser:
		return mdtext.PathURL("page", p.Home())
	}
	return "/"
}

// SpaceOrder: the names of the made spaces user is in (SpacePlaces), in
// the order a view of tasks over several spaces shows them (OpenOrder): by
// title, A–Z whatever the case, then by name.
// Open to the doors: only the spaces the asker is in, in the order a view
// shows them.
//
//zone:door
func (ac *Access) SpaceOrder(user Asker) []string {
	places := ac.SpacePlaces(user)
	title := make(map[string]string, len(places))
	names := make([]string, len(places))
	for i, p := range places {
		names[i], title[p.Name] = p.Name, strings.ToLower(ac.SpaceTitle(p))
	}
	slices.SortStableFunc(names, func(a, b string) int { return cmp.Or(strings.Compare(title[a], title[b]), strings.Compare(a, b)) })
	return names
}

// GuideWhose: whose a guide kept at the page slug is, for an assistant
// that is given it: "the wiki's guide, written by its admins", "the guide
// of the space "Recipes", written by its owners" for a space's (its title
// quoted, so that it can't end these words), "your own guide" in a
// personal space. Of a space user doesn't see (any more: SpaceTitleTo) it
// names none: "the guide of a space, written by its owners".
// Open to the doors: the words that head a guide for an assistant, with no
// name of a space it doesn't see.
//
//zone:door
func (ac *Access) GuideWhose(slug string, user Asker) string {
	switch p := ac.PlaceOf(slug); p.Kind {
	case place.OfGuide:
		return "the wiki's guide, written by its admins"
	case place.OfEveryone, place.OfSpace:
		if title := ac.SpaceTitleTo(p, user); title != "" {
			return "the guide of the space " + strconv.Quote(title) + ", written by its owners"
		}
		return "the guide of a space, written by its owners"
	case place.OfUser:
		return "your own guide"
	}
	return ""
}

// GuideConfirmedBy: who confirms or dismisses a change proposed to the guide
// at the page slug, in words: who writes it in the browser; "" of a page no
// change is proposed to (MayProposeGuide).
// Open to the doors: the words of a tool's answer, which name no one.
//
//zone:door
func (ac *Access) GuideConfirmedBy(slug string) string {
	if ac.PlaceOf(slug).WikiGuide() {
		return "an admin of this wiki"
	}
	if ac.SharedGuide(slug) {
		return "an owner of its space"
	}
	return ""
}

// mainTitle: what the main space is called (its file's title, else Wiki).
func (ac *Access) mainTitle() string { return mainTitleIn(ac.Settings()) }

// mainTitleIn: mainTitle under the settings s.
func mainTitleIn(s *people.Settings) string {
	if k := s.Spaces().MainKept(); k != nil {
		return k.Title
	}
	return people.MainSpaceTitle
}

// toldOfOneSet: what say says of a place its asker user sees (sees), both
// asked of one set of settings (UnderOneSet), so who was just taken off it
// is told none of what came after; the zero T where they don't see it.
// What names a place's people or its title asks here, though the door asked
// before who sees the place.
func toldOfOneSet[T any](ac *Access, user Asker, sees func() bool, say func() T) (told T) {
	ac.UnderOneSet(user, func(*people.Settings) {
		var none T
		if told = none; sees() {
			told = say()
		}
	})
	return told
}

// toldOf: what say says of the place p to user, who sees it, of one set of
// settings (toldOfOneSet).
func (ac *Access) toldOf(p place.Place, user Asker, say func() string) string {
	return toldOfOneSet(ac, user, func() bool { return ac.Sees(p, user) }, say)
}

// SpaceTitleTo: the title of the space p (SpaceTitle) as user is told it:
// "" where they don't see it (any more: toldOf).
// Open to the doors: it gives the title only to who sees the space.
//
//zone:door
func (ac *Access) SpaceTitleTo(p place.Place, user Asker) string {
	return ac.toldOf(p, user, func() string { return ac.SpaceTitle(p) })
}

// SpaceLabelTo: SpaceLabel as user is told it, as SpaceTitleTo.
// Open to the doors: it gives the label only to who sees the space.
//
//zone:door
func (ac *Access) SpaceLabelTo(p place.Place, user Asker) string {
	return ac.toldOf(p, user, func() string { return ac.SpaceLabel(p) })
}

// MarkLabelTo: MarkLabel as user is told it, as SpaceTitleTo.
// Open to the doors: it gives the label only to who sees the space.
//
//zone:door
func (ac *Access) MarkLabelTo(p place.Place, user Asker) string {
	return ac.toldOf(p, user, func() string { return ac.MarkLabel(p, user) })
}

// SpaceTip: the space p by its label and who sees its pages ("dev: anna and
// bo see its pages"), for the tip of a link to it; "" where user doesn't see
// it (any more: toldOf).
// Open to the doors: it gives the words only to who sees the space.
//
//zone:door
func (ac *Access) SpaceTip(p place.Place, user Asker) string {
	return ac.toldOf(p, user, func() string { return ac.SpaceLabel(p) + ": " + ac.WhoSees(p) + " its pages" })
}

// ListMembersTo: the members of the list l (ListMembers) as user is told
// them: none where they don't see the list (any more: toldOfOneSet).
// Open to the doors: it gives the names only to who sees the list.
//
//zone:door
func (ac *Access) ListMembersTo(l tasksyntax.ListInfo, user Asker) []string {
	return toldOfOneSet(ac, user, func() bool { return ac.CanSeeList(user, l) }, func() []string { return ac.ListMembers(l) })
}

// PageSeenBy: a line saying to user who sees the page slug, when it isn't everyone
// (a made space's by its title and its member list as written, with the
// people it comes to, and its folder as the wiki's layout keeps it)
// ("" for a page of a main space everyone is in): what an assistant must
// know before it quotes the page elsewhere, or links to it from a page more
// people read. For a page user doesn't see (any more) it says that alone,
// naming nothing, as "" would read as everyone's.
// Open to the doors: an assistant is told who reads a page before it quotes
// it; only who sees it is.
//
//zone:door
func (ac *Access) PageSeenBy(slug string, user Asker) (said string) {
	ac.UnderOneSet(user, func(*people.Settings) {
		said = "\nseen by: " + notYoursSaid + ". Not for any other page or task"
		if ac.CanSee(user, slug) {
			said = ac.pageSeenBy(slug)
		}
	})
	return said
}

// notYoursSaid: what an assistant is told in place of who sees a page or a
// list that its user doesn't see any more.
const notYoursSaid = "others, not the user any more"

// pageSeenBy: PageSeenBy's words, whoever asks.
func (ac *Access) pageSeenBy(slug string) string {
	switch p := ac.PlaceOf(slug); p.Kind {
	case place.OfEveryone:
		if !ac.everyoneIn(p) {
			return "\nseen by: the space " + ac.mainTitle() + " only, the main space (" +
				strings.TrimSuffix(strings.TrimSuffix(ac.WhoSees(p), " sees"), " see") + "). Not for a page or task outside it"
		}
	case place.OfUser:
		return "\nseen by: only " + p.Name + " (a private page" + ac.folderSaid(p, ", in ") + ")"
	case place.OfSpace:
		return "\nseen by: the space " + ac.SpaceTitle(p) + " (" + ac.entriesSaid(p) + ": " +
			strings.TrimSuffix(strings.TrimSuffix(ac.WhoSees(p), " sees"), " see") +
			ac.folderSaid(p, "; its folder is ") + "). Not for a page or task outside the space"
	}
	return ""
}

// folderSaid: p's folder (dev/) after lead, for the seen-by words; "" where
// none is kept for p, never a bare "/".
func (ac *Access) folderSaid(p place.Place, lead string) string {
	if folder := p.LinkedFolder(); folder != "" {
		return lead + folder + "/"
	}
	return ""
}

// ListSeenBy: who sees a list of owner and its tasks, said to user, by its space, as
// PageSeenBy says it of a page: "the space Wiki, the main space
// (everyone who uses the wiki)" or, narrowed, "(alice and carol)"; "the
// space Recipes (@family, bob: anna, bob and carol)"; "only alice (a
// private list, in ~/alice/home/)";
// notYoursSaid where user doesn't see its tasks (any more).
// Open to the doors: an assistant is told who sees a list; only who sees it
// is.
//
//zone:door
func (ac *Access) ListSeenBy(owner Owner, user Asker) (said string) {
	ac.UnderOneSet(user, func(*people.Settings) {
		said = notYoursSaid
		if ac.SeesTasksAt(user, ac.OwnerPlace(owner)) {
			said = ac.listSeenBy(owner)
		}
	})
	return said
}

// listSeenBy: ListSeenBy's words, whoever asks.
func (ac *Access) listSeenBy(owner Owner) string {
	p := ac.OwnerPlace(owner)
	who := strings.TrimSuffix(strings.TrimSuffix(ac.WhoSees(p), " sees"), " see")
	switch p.Kind {
	case place.OfEveryone:
		if ac.everyoneIn(p) {
			who = "everyone who uses the wiki"
		}
		return "the space " + ac.mainTitle() + ", the main space (" + who + ")"
	case place.OfUser:
		return "only " + p.Name + " (a private list" + ac.folderSaid(p, ", in ") + ")"
	case place.OfSpace:
		return "the space " + ac.SpaceLabel(p) + " (" + ac.entriesSaid(p) + ": " + who + ")"
	}
	return ""
}

// ListSpaceSaid: the space of a list of owner in a few words, said to user, for a line
// of lists: "the space Wiki, the main space", "the space Recipes"
// (SpaceLabel), "private: only the user sees it"; "" where user doesn't see
// its tasks (any more: toldOfOneSet).
// Open to the doors: a tool's line of a list says its space; only to who
// sees it.
//
//zone:door
func (ac *Access) ListSpaceSaid(owner Owner, user Asker) string {
	return toldOfOneSet(ac, user, func() bool { return ac.SeesTasksAt(user, ac.OwnerPlace(owner)) }, func() string { return ac.listSpaceSaid(owner) })
}

// listSpaceSaid: ListSpaceSaid's words, whoever asks.
func (ac *Access) listSpaceSaid(owner Owner) string {
	switch p := ac.OwnerPlace(owner); p.Kind {
	case place.OfEveryone:
		return "the space " + ac.mainTitle() + ", the main space"
	case place.OfUser:
		return "private: only the user sees it"
	case place.OfSpace:
		return "the space " + ac.SpaceLabel(p)
	}
	return ""
}

// entriesSaid: the made space p's member list as written, its entries'
// names without their roles ("@family, bob"), more than eight by their
// number; "no entry" for none, or one whose file can't be read, which
// takes in no one. An ended space's is the list as it stood.
func (ac *Access) entriesSaid(p place.Place) string {
	sp, ok := ac.Space(p.Name)
	if !ok || sp.Broken != "" || len(sp.Entries) == 0 {
		return "no entry"
	}
	if len(sp.Entries) > 8 {
		return store.Itoa(len(sp.Entries)) + " entries"
	}
	var who []string
	for _, e := range sp.Entries {
		who = append(who, e.Who)
	}
	return strings.Join(who, ", ")
}

// WhoOpens: who can open an upload of owner, in words for a tool's answer to user:
// everyone for the main space's while its everyone is in it, else who is
// in it, no one for a place that keeps none (no
// one's: UploadPath refuses it before anything is said). The main space by
// its title only where user sees it (any more: SpaceTitleTo).
// Open to the doors: a tool's answer says who can open the upload it was
// asked about.
//
//zone:door
func (ac *Access) WhoOpens(owner place.Place, user Asker) string {
	switch owner.Kind {
	case place.OfEveryone:
		if !ac.everyoneIn(owner) {
			if title := ac.SpaceTitleTo(owner, user); title != "" {
				return "the space " + title + "'s: only who is in it can open it"
			}
			return "the main space's: only who is in it can open it"
		}
		return "everyone who uses the wiki can open it"
	case place.OfUser:
		return "private: only " + owner.Name + " can open it"
	case place.OfSpace:
		return "the group's: only who is in @" + owner.Name + " can open it"
	case place.OfTask:
		return "the task's: who sees the task can open it"
	}
	return "no one can open it"
}

// ListSpacesReached: the spaces whose lists user sees (ListSpaceOwner), by
// the words of a list's address (PlaceName): main, private, their private
// spaces (private/<name>, as the store has them: Owners), then the made
// spaces they are in as SpacePlaces gives them. What a write aimed at
// another space is told are its own, which names no space but these.
// Open to the doors: only the spaces the asker sees, for a refusal to name.
//
//zone:door
func (ac *Access) ListSpacesReached(user Asker) []string {
	var out []string
	if ac.SeesTasksAt(user, place.Everyone()) {
		out = append(out, tasksyntax.AddressMain)
	}
	if ac.HasPrivate(user) {
		out = append(out, tasksyntax.AddressPrivate)
	}
	for _, o := range ac.TaskFiles.Owners(user) {
		if _, ok := o.Space(); ok && ac.SeesTasksAt(user, ac.OwnerPlace(o)) {
			out = append(out, PlaceName(ac.OwnerPlace(o)))
		}
	}
	for _, p := range ac.SpacePlaces(user) {
		if ac.SeesTasksAt(user, p) {
			out = append(out, PlaceName(p))
		}
	}
	return out
}

// PlaceName: a place as in: names it: main (the main space and the wiki's
// guide), private (a user's personal space), private/<name> (another
// private space of theirs, which in:private takes in too) or the space's
// name; "" for no one's.
func PlaceName(p place.Place) string {
	switch p.Kind {
	case place.OfEveryone, place.OfGuide:
		return textsearch.PlaceMain
	case place.OfUser:
		if p.Space != "" {
			return textsearch.PlacePrivate + "/" + p.Space
		}
		return textsearch.PlacePrivate
	case place.OfSpace:
		return p.Name
	}
	return ""
}

// SpaceKey: the name of the made space p, by which a browser remembers
// it opened it last (the order of the Spaces menu); "" for any other place.
// Open to the doors: read off the place alone: the browser remembers a space
// by it.
//
//zone:door
func SpaceKey(p place.Place) string {
	if p.Kind == place.OfSpace {
		return p.Name
	}
	return ""
}

// PlaceSign: the sign of a place that isn't everyone's, as its crumb, a
// task or a search result carries it, by the name it is drawn under
// (sign_… in web's partials/icons.html, js/icons.js): "private" a user's
// own, "people" a group's; "" for any other. It goes beside a label, never
// in it: a title is its owner's text and may begin with a lock itself.
func PlaceSign(p place.Place) string {
	switch p.Kind {
	case place.OfUser:
		return "private"
	case place.OfSpace:
		return "people"
	}
	return ""
}

// SignedText: label with the sign of p (PlaceSign) before it as a
// character, for where only text can stand: an <option>, a window's title.
// Open to the doors: words made of its arguments.
//
//zone:door
func SignedText(p place.Place, label string) string {
	switch PlaceSign(p) {
	case "private":
		return "🔒 " + label
	case "people":
		return "👥 " + label
	}
	return label
}

// WhoSeesText: label, a space's in an <option>, with who sees what is put
// there in words, as a title may begin with a lock itself: "Team: its
// members see it", private "Journal: only you" (the List field's twin:
// js/tasklistfield.js).
// Open to the doors: words made of its arguments.
//
//zone:door
func WhoSeesText(label string, private bool) string {
	if private {
		return label + ": only you"
	}
	return label + ": its members see it"
}

// PlaceMark: the mark of a place that isn't everyone's, and what it says
// of a page there: 🔒 for the user's own private page, 👥 and
// the space's title (SpaceTitle) for a made space's and for the main
// space's while its everyone isn't in it ("dev: anna, bo and carol see this
// page", "Wiki: alice and dana see this page"; more than markNames people
// are said by their number, "dev: 8 people see this page"), its list by
// role where an entry of it reads ("Handbook: everyone reads, @hr writes":
// whoReadsWrites). A list that can't be read takes in no one, and is said
// so ("nobody sees this page").
func (ac *Access) PlaceMark(p place.Place) (icon, title string) {
	icon, name, who, _ := ac.placeWho(p)
	if icon == "" {
		return "", ""
	}
	return icon, name + ": " + who
}

// placeWho: PlaceMark's parts: the icon, the place's name in it (its
// title), who sees a page there and, where that is their number, their
// names (markTip); all empty for a place with no mark.
func (ac *Access) placeWho(p place.Place) (icon, name, who, tip string) {
	switch p.Kind {
	case place.OfUser:
		return "🔒", ac.privateTitle(p), "only you see this page", ""
	case place.OfEveryone:
		if ac.everyoneIn(p) {
			return "", "", "", ""
		}
	case place.OfSpace:
	default:
		return "", "", "", ""
	}
	if who, ok := ac.whoReadsWrites(p); ok {
		return "👥", ac.SpaceTitle(p), who, ""
	}
	seers := ac.PlaceSeers(p)
	return "👥", ac.SpaceTitle(p), whoSee(seers, markNames) + " this page", markTip(seers)
}

// Mark is what the row above a page's title says of who sees it
// (PageMark, the file row): the space's label, its home and the words,
// which start with the label, and Tip, the people's names where the words
// say only their number (markTip); Label "" for no mark. The page view
// draws 🔒 for a page of the user's own (MarkedAs), 👥 for any other.
// Open to the doors: the type of the mark above a page.
//
//zone:door
type Mark struct {
	// Label: the space's label, "" for no mark. Open to the doors: the page
	// draws it.
	//
	//zone:door
	Label string
	// Href: the space's home. Open to the doors: the mark links to it.
	//
	//zone:door
	Href string
	// Title: who sees the page, in words that start with the label, the
	// personal space's with Private whatever its title. Open to the doors:
	// the page draws it.
	//
	//zone:door
	Title string
	// Tip: the people's names where the words say only their number. Open to
	// the doors: the mark's tip says it.
	//
	//zone:door
	Tip string
}

// PageMark: the mark of the page slug, of a made space, of the main space
// while its everyone isn't in it, or of a private space (placeWho), by its
// label (MarkLabel: its title, with its
// name where the title is another space's too, in the words as well, so a
// space made to look like another is told apart where it says who sees
// the page) and leading to its home; the personal space's says Private
// whatever its title, as what the row tells is who sees the page. None for
// any other page, nor for a page user doesn't see (any
// more: toldOfOneSet). A made space whose list so far takes
// in user alone says so ("Recipes: only you so far"), from who it takes in
// (PlaceSeers), however the list is written.
// Open to the doors: the mark above a page, only for who sees it.
//
//zone:door
func (ac *Access) PageMark(slug string, user Asker) Mark {
	return toldOfOneSet(ac, user, func() bool { return ac.CanSee(user, slug) }, func() Mark { return ac.pageMark(slug, user) })
}

// pageMark: PageMark, whether or not user sees the page.
func (ac *Access) pageMark(slug string, user Asker) Mark {
	p := ac.PlaceOf(slug)
	icon, _, who, tip := ac.placeWho(p)
	if icon == "" {
		return Mark{}
	}
	if p.Kind == place.OfSpace && slices.Equal(ac.PlaceSeers(p), []string{user.Name}) {
		who = "only you so far"
	}
	label := ac.MarkLabel(p, user)
	said := label
	if p.Kind == place.OfUser && p.Space == "" {
		said = privateWord
	}
	return Mark{Label: label, Href: ac.HomeURL(p), Title: said + ": " + who, Tip: tip}
}

// MarkedAs: a place as the templates and the browser's code are told it,
// which draw its mark themselves (the page view, the page list, the page
// menu, a link to a new page): private for a user's own (🔒), group the
// group's name for a group's (👥, and its home's link); neither for
// everyone's, a task's or no one's. And in, what search's in: names it
// (PlaceName), by which the page list's Where filters.
// Open to the doors: read off the place alone, for a page or a link to be
// drawn with its mark.
//
//zone:door
func MarkedAs(p place.Place) (private bool, group, in string) {
	switch p.Kind {
	case place.OfUser:
		return true, "", PlaceName(p)
	case place.OfSpace:
		return false, p.Name, PlaceName(p)
	}
	return false, "", PlaceName(p)
}

// Choice: an entry of a menu: what it opens or sends (a link's href, an
// option's value) and what it says.
// Open to the doors: the type of a menu's entry.
//
//zone:door
type Choice struct {
	// Value: what the entry opens or sends. Open to the doors: the menu is
	// drawn with it.
	//
	//zone:door
	Value string
	// Label: what the entry says. Open to the doors: the menu is drawn with
	// it.
	//
	//zone:door
	Label string
}

// PrivateWhere: search's Where rows of the private spaces of user besides
// the personal one (whose row is Private): each its in: (private/<name>,
// PlaceName) and its label (MarkLabel). None where they have no Private.
// Open to the doors: only the asker's own private spaces, for search's
// Where.
//
//zone:door
func (ac *Access) PrivateWhere(user Asker) []Choice {
	var out []Choice
	for _, p := range ac.PrivatePlaces(user) {
		if p.Space != "" {
			out = append(out, Choice{PlaceName(p), ac.MarkLabel(p, user)})
		}
	}
	return out
}

// NewFrom: how a link to a new page says where it was (?from=…, read back
// by NewFromRE in private.go): "private" on one of the user's private
// pages, "private:<name>" on a page of their private space name,
// "group:<name>" on a group's.
// Open to the doors: read off the place alone: a link to a new page says by
// it where it was.
//
//zone:door
func NewFrom(source place.Place) string {
	if g := source.Group(); g != "" {
		return "group:" + g
	}
	if source.Kind == place.OfUser && source.Space != "" {
		return "private:" + source.Space
	}
	return "private"
}

// HomeFor: where slug is the home of a made space or of a user's (their
// personal space or a private space), the words a form names that space
// by (NewFrom: group:<name>, private, private:<space>) and its place;
// "" for any other page, the wiki's own home among them.
func (ac *Access) HomeFor(slug string) (string, place.Place) {
	p := ac.PlaceOf(slug)
	if slug != p.Home() || p.LinkedFolder() == "" {
		return "", p
	}
	return NewFrom(p), p
}

// LinkMark: the class and title of a link to a page kept at p that not
// every reader of the page it is on sees (render.go wikilinker): a group's
// names the group; any other is private to whoever sees it.
// Open to the doors: words and a class read off the place alone, for a link
// to be drawn with its mark.
//
//zone:door
func LinkMark(p place.Place) (class, title string) {
	if p.Kind == place.OfSpace {
		return "wikilink wikilink-group", ` title="Links to a page of @` + p.Name + `: others see plain text"`
	}
	return "wikilink wikilink-private", ` title="Links to a private page: others see plain text"`
}

// FolderLabel: the folder dir, p's folder or one inside it, as it is named
// to user, who sees it (a search result's line, the folders a note can
// be filed in), beside its sign (PlaceSign): "Private" and "Private/notes"
// in a user's own, by its label (MarkLabel), so two of one title are told
// apart; "dev" and "dev/specs" in a group's; dir as it is
// anywhere else.
func (ac *Access) FolderLabel(p place.Place, dir string, user Asker) string {
	switch p.Kind {
	case place.OfUser:
		return ac.MarkLabel(p, user) + strings.TrimPrefix(dir, p.LinkedFolder())
	case place.OfSpace:
		return p.Name + strings.TrimPrefix(dir, p.LinkedFolder())
	}
	return dir
}

// Crumb is a breadcrumb's step: a label and, unless it is where you are, a
// link; Folder for one of the folders a view is in, which a narrow row
// may leave out (js/chrome.js); Sign the place's (PlaceSign) on its own
// crumb (PlaceCrumb), "" on any other.
// Open to the doors: the type of a breadcrumb's step.
//
//zone:door
type Crumb struct {
	// Label: what the step says. Open to the doors: a view makes its own
	// steps, and draws them.
	//
	//zone:door
	Label string
	// Href: where the step leads, "" where you are. Open to the doors: a view
	// makes its own steps, and draws them.
	//
	//zone:door
	Href string
	// Folder: the step is one of the folders a view is in. Open to the doors:
	// a narrow row leaves such a step out.
	//
	//zone:door
	Folder bool
	// Sign: the place's sign on its own crumb, "" on any other. Open to the
	// doors: the row draws it.
	//
	//zone:door
	Sign string
}

// PlaceCrumb: the first crumb of a page kept at p, in its folder, for user
// (buildBreadcrumb): the place itself, by its sign (PlaceSign) and label
// (MarkLabel), where they see it: a lock and "Private", or the title it was
// given, in their personal space, "Journal" in another private one, people and "Dev team" in a
// space they are in, its Href the web's to set (the place's folder view). ok false
// anywhere else: the page's folders are crumbs as in the wiki.
// Open to the doors: the first breadcrumb of a page, only for who sees its
// place.
//
//zone:door
func (ac *Access) PlaceCrumb(p place.Place, user Asker) (Crumb, bool) {
	sign := PlaceSign(p)
	c := toldOfOneSet(ac, user, func() bool { return sign != "" && ac.Sees(p, user) }, func() Crumb {
		return Crumb{Label: ac.MarkLabel(p, user), Sign: sign}
	})
	return c, c != Crumb{}
}

// HomeText: what a place's home page (place.Place.Home) holds when Zonewiki
// makes it: the text of a user's personal space or of another private
// space of theirs, headed by its title, a group's (which asks what the
// group is for), and for any other a heading alone. It asks no one: a home
// is made by who writes in it.
func (ac *Access) HomeText(p place.Place) string {
	switch p.Kind {
	case place.OfUser:
		if p.Space != "" {
			return PrivateSpaceHomeText(ac.privateTitle(p))
		}
		return PrivateHomeText(ac.privateTitle(p))
	case place.OfSpace:
		return GroupHomeText(p.Name)
	}
	return "# Home\n\n"
}

// NamesOr: names in a row, the first most of them and how many more
// ("anna, bo and 12 others"), the value of a text's %s: the names alone
// are no words of any language and stay a tasksyntax.NameList, the more a text of the
// catalog. No names are none ("").
func NamesOr(names []string, most int) fmt.Stringer {
	if len(names) > most {
		return msgNamesAndOthers.With(strings.Join(names[:most], ", "), len(names)-most)
	}
	return tasksyntax.NameList(strings.Join(names, ", "))
}

// NamesAnd: names in a row, the last after "and" ("@dev and bob", "anna,
// bo and carol"), one name as it is.
func NamesAnd(names []string) fmt.Stringer {
	if len(names) == 1 {
		return tasksyntax.NameList(names[0])
	}
	return msgNamesAnd.With(tasksyntax.NameList(strings.Join(names[:len(names)-1], ", ")), tasksyntax.NameList(names[len(names)-1]))
}
