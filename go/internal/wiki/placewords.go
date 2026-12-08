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

package wiki

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

// PlaceWho: who sees what is kept at p, in words: "everyone who uses this
// wiki" (the main space while its everyone is in it), "the space Wiki
// (anna, bo)" (the main space without), "@dev (anna, bo)", "only alice",
// "nobody".
func (wk *Wiki) PlaceWho(p Place) said {
	switch p.Kind {
	case place.OfEveryone:
		if wk.everyoneIn(p) {
			return msgPlaceWhoEveryone.With()
		}
		if seers := wk.PlaceSeers(p); len(seers) > 0 {
			return msgPlaceWhoMain.With(wk.mainTitle(), namesOr(seers, 8))
		}
		return msgPlaceWhoMain.With(wk.mainTitle(), msgPlaceWhoNobody.With())
	case place.OfGuide:
		return msgPlaceWhoGuide.With()
	case place.OfUser:
		return msgPlaceWhoUser.With(p.Name)
	case place.OfSpace:
		if seers := wk.PlaceSeers(p); len(seers) > 0 {
			return msgPlaceWhoGroup.With(p.Name, namesOr(seers, 8))
		}
		return msgPlaceWhoGroup.With(p.Name, msgPlaceWhoNobody.With())
	}
	return msgPlaceWhoNobody.With()
}

// spaceWords: a space as a move's question names it (moveQuestion) and
// Share… offers it: its title (a made space's own, else its name; the main
// space's where its file sets one, else "the main space"; someone's
// personal space; a private space's title (privateTitle); the wiki's guide, whose fixed list is said as who reads
// and who writes it), and its member list as written, each
// entry once ("@family and bob", "everyone"; more than eight by their
// number), without a verb and with one ("@dev sees", "@family and bob
// see"). Read from the place's member list, whatever it says, so the main
// space is said by its list too.
func (wk *Wiki) spaceWords(p Place) (title, list, sees fmt.Stringer) {
	switch p.Kind {
	case place.OfEveryone:
		title = tasksyntax.MsgSpaceMain.With()
		if t := wk.mainTitle(); t != people.MainSpaceTitle {
			title = tasksyntax.NameList(t)
		}
	case place.OfUser:
		title = msgSpacePersonal.With(p.Name)
		if p.Space != "" {
			title = tasksyntax.NameList(wk.privateTitle(p)) // a private space, by its title
		}
	case place.OfSpace:
		title = tasksyntax.NameList(p.Name)
		if sp, ok := wk.Space(p.Name); ok && sp.Title != "" {
			title = tasksyntax.NameList(sp.Title)
		}
	case place.OfGuide:
		// A fixed list, everyone:reads, admins:writes: said as what it is.
		return msgSpaceGuide.With(), msgGuideList.With(), msgGuideSees.With()
	default:
		title = msgPlaceWhoNobody.With()
	}
	l, _ := wk.members(p)
	list, sees = listWords(l)
	return title, list, sees
}

// listWords: a member list as written, each entry once, and with a verb:
// spaceWords' list and sees, of a place's list or of one typed (Share…).
func listWords(l memberList) (list, sees fmt.Stringer) {
	var entries []string
	for _, e := range l.Entries() {
		if w := e.Word(); w != "" && !slices.Contains(entries, w) {
			entries = append(entries, w)
		}
	}
	switch {
	case len(entries) == 0:
		list = msgPlaceWhoNobody.With()
	case len(entries) > 8:
		return msgSpaceEntries.With(len(entries)), msgListSee.With(msgSpaceEntries.With(len(entries)))
	default:
		list = namesAnd(entries)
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
func (wk *Wiki) whoReadsWrites(p Place) (string, bool) {
	l, _ := wk.members(p)
	roles := map[string]SpaceRole{}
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
	var who fmt.Stringer = namesAnd(entries)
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
// see", "nobody sees".
func (wk *Wiki) WhoSees(p Place) string {
	who := wk.PlaceSeers(p)
	switch {
	case len(who) == 0:
		return "nobody sees"
	case len(who) == 1:
		return who[0] + " sees"
	case len(who) > 8:
		return store.Itoa(len(who)) + " people see"
	}
	return strings.Join(who[:len(who)-1], ", ") + " and " + who[len(who)-1] + " see"
}

// everyoneIn: the main space p takes in everyone who uses the wiki: its
// list has everyone in it (or the wiki has no users).
func (wk *Wiki) everyoneIn(p Place) bool {
	list, _ := wk.members(p)
	return slices.ContainsFunc(list.Entries(), memberEntry.Anyone)
}

// SpaceLabel: what the space p is called where it is offered among others
// (a menu, a choice): its title (SpaceTitle) and, for a made space whose
// title isn't its name, the name too ("The garden (garden)"). A title is
// anyone's to give, the name its own: two spaces of one title are told
// apart, and one made to look like another is seen for what it is.
func (wk *Wiki) SpaceLabel(p Place) string {
	title := wk.SpaceTitle(p)
	if p.Kind == place.OfSpace && title != p.Name {
		return title + " (" + p.Name + ")"
	}
	return title
}

// offeredTitle: what Share… calls the space p beside its question: its
// title as the questions say it (spaceWords), a made space's with its
// name (SpaceLabel), so two spaces of one title are told apart, a private
// space besides the personal one by 🔒 and its title.
func (wk *Wiki) offeredTitle(p Place) string {
	switch {
	case p.Kind == place.OfSpace:
		return wk.SpaceLabel(p)
	case p.Kind == place.OfUser && p.Space != "":
		return "🔒 " + wk.privateTitle(p)
	}
	title, _, _ := wk.spaceWords(p)
	return title.String()
}

// MainLabel: what a menu that offers the main space beside others (a
// list's or a page's For, search's Where) calls it, for user: its title
// where one is set and user is in it, as Share… says it (offeredTitle),
// else "The main space".
func (wk *Wiki) MainLabel(user Asker) string {
	if t := wk.mainTitle(); t != people.MainSpaceTitle && wk.Sees(place.Everyone(), user) {
		return t
	}
	return "The main space"
}

// goneSaid: why no one writes the tasks of p, a private space without its
// file (SpaceGoneIn), in the words making a list there says of a private
// space its user hasn't (newListOwner): only its user is ever told, and
// the words don't tell a removed space from one never made.
func goneSaid(p Place) said { return msgListNoPrivateSpace.With(p.Space) }

// SpaceTitle: what the space p is called on the screen: the main space's
// title (Wiki by default), a made space's (its name by default), a
// private space's (privateTitle: the personal space "Private"); "" for
// any other place.
func (wk *Wiki) SpaceTitle(p Place) string {
	switch p.Kind {
	case place.OfEveryone:
		return wk.mainTitle()
	case place.OfSpace:
		if sp, ok := wk.Space(p.Name); ok {
			return sp.Title
		}
		return p.Name
	case place.OfUser:
		return wk.privateTitle(p)
	}
	return ""
}

// privateTitle: what the private space p, a user's place, is called: the
// personal space (Space "") "Private", another by its file's title (its
// name where it has none, or no file is read). The one title of a user's
// place, for SpaceTitle and the words that carry no Wiki (folderLabel),
// so a private space is called as the personal one is. A title, never a
// key: what names the space is its name.
func (wk *Wiki) privateTitle(p Place) string {
	if p.Space == "" {
		return "Private"
	}
	if k := wk.Settings().Spaces().PrivateKept(p.Name, p.Space); k != nil && k.Broken == "" && k.Title != "" {
		return k.Title
	}
	return p.Space
}

// MarkLabel: what the space p is called in a page's mark, its crumb and
// the Private menu, for user: its title (SpaceTitle), and where that is
// also the main space's or another space's user is in (a made or a private
// one, the personal space's Private among them) its name too ("The garden
// (garden)", "Private (work)"), as a title is anyone's to give and a space
// made to look like another is seen for what it is; and where it is
// another's title and name (namedLabel), so no two show one label.
func (wk *Wiki) MarkLabel(p Place, user Asker) string {
	label := wk.SpaceTitle(p)
	if p.Kind != place.OfSpace && (p.Kind != place.OfUser || p.Space == "") {
		return label
	}
	others := append(wk.SpacePlaces(user), wk.PrivatePlaces(user)...)
	if !strings.EqualFold(label, wk.mainTitle()) && !slices.ContainsFunc(others, func(q Place) bool {
		return q != p && (strings.EqualFold(label, wk.SpaceTitle(q)) || strings.EqualFold(label, wk.namedLabel(q)))
	}) {
		return label
	}
	return wk.namedLabel(p)
}

// namedLabel: the space p's title with its name, as MarkLabel says it where
// the title alone is another's, or another's title and name ("X (b)"): a
// made space's SpaceLabel, a private space's "title (name)".
func (wk *Wiki) namedLabel(p Place) string {
	if p.Kind == place.OfUser && p.Space != "" {
		return wk.SpaceTitle(p) + " (" + p.Space + ")"
	}
	return wk.SpaceLabel(p)
}

// HomeURL: where the home of the space p is opened: the main space's /,
// the personal space's /private, a made space's /groups/<name>, another
// private space's home page.
func HomeURL(p Place) string {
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
func (wk *Wiki) SpaceOrder(user Asker) []string {
	places := wk.SpacePlaces(user)
	title := make(map[string]string, len(places))
	names := make([]string, len(places))
	for i, p := range places {
		names[i], title[p.Name] = p.Name, strings.ToLower(wk.SpaceTitle(p))
	}
	slices.SortStableFunc(names, func(a, b string) int { return cmp.Or(strings.Compare(title[a], title[b]), strings.Compare(a, b)) })
	return names
}

// GuideWhose: whose a guide kept at the page slug is, for an assistant
// that is given it: "" for the wiki's guide, "the guide of the space
// Recipes, written by its owners" for a space's, "your own guide" in a
// personal space.
func (wk *Wiki) GuideWhose(slug string) string {
	if wk.Settings().Users == nil {
		return "" // no spaces: every guide is the wiki's one user's
	}
	switch p := wk.PlaceOf(slug); p.Kind {
	case place.OfEveryone, place.OfSpace:
		return "the guide of the space " + wk.SpaceTitle(p) + ", written by its owners"
	case place.OfUser:
		return "your own guide"
	}
	return ""
}

// mainTitle: what the main space is called (its file's title, else Wiki).
func (wk *Wiki) mainTitle() string {
	if sp, ok := wk.MainSpace(); ok {
		return sp.Title
	}
	return people.MainSpaceTitle
}

// PageSeenBy: a line saying who sees the page slug, when it isn't everyone
// (a made space's by its title and its member list as written, with the
// people it comes to)
// ("" for a page of a main space everyone is in): what an assistant must
// know before it quotes the page elsewhere, or links to it from a page more
// people read.
func (wk *Wiki) PageSeenBy(slug string) string {
	switch p := wk.PlaceOf(slug); p.Kind {
	case place.OfEveryone:
		if !wk.everyoneIn(p) {
			return "\nseen by: the space " + wk.mainTitle() + " only, the main space (" +
				strings.TrimSuffix(strings.TrimSuffix(wk.WhoSees(p), " sees"), " see") + "). Not for a page or task outside it"
		}
	case place.OfUser:
		return "\nseen by: only " + p.Name + " (a private page, in " + p.Folder() + "/)"
	case place.OfSpace:
		return "\nseen by: the space " + wk.SpaceTitle(p) + " (" + wk.entriesSaid(p) + ": " +
			strings.TrimSuffix(strings.TrimSuffix(wk.WhoSees(p), " sees"), " see") +
			"; its folder is " + p.Folder() + "/). Not for a page or task outside the space"
	}
	return ""
}

// ListSeenBy: who sees a list of owner and its tasks, by its space, as
// PageSeenBy says it of a page: "the space Wiki, the main space
// (everyone who uses the wiki)" or, narrowed, "(alice and carol)"; "the
// space Recipes (@family, bob: anna, bob and carol)"; "only alice (a
// private list, in spaces/~/alice/)". "" without users, where everyone
// sees every list.
func (wk *Wiki) ListSeenBy(owner Owner) string {
	if wk.Settings().Users == nil {
		return ""
	}
	p := wk.OwnerPlace(owner)
	who := strings.TrimSuffix(strings.TrimSuffix(wk.WhoSees(p), " sees"), " see")
	switch p.Kind {
	case place.OfEveryone:
		if wk.everyoneIn(p) {
			who = "everyone who uses the wiki"
		}
		return "the space " + wk.mainTitle() + ", the main space (" + who + ")"
	case place.OfUser:
		return "only " + p.Name + " (a private list, in " + p.Folder() + "/)"
	case place.OfSpace:
		return "the space " + wk.SpaceLabel(p) + " (" + wk.entriesSaid(p) + ": " + who + ")"
	}
	return ""
}

// ListSpaceSaid: the space of a list of owner in a few words, for a line
// of lists: "the space Wiki, the main space", "the space Recipes"
// (SpaceLabel), "private: only the user sees it"; "" without users.
func (wk *Wiki) ListSpaceSaid(owner Owner) string {
	if wk.Settings().Users == nil {
		return ""
	}
	switch p := wk.OwnerPlace(owner); p.Kind {
	case place.OfEveryone:
		return "the space " + wk.mainTitle() + ", the main space"
	case place.OfUser:
		return "private: only the user sees it"
	case place.OfSpace:
		return "the space " + wk.SpaceLabel(p)
	}
	return ""
}

// entriesSaid: the made space p's member list as written, its entries'
// names without their roles ("@family, bob"), more than eight by their
// number; "no entry" for none, or one whose file can't be read, which
// takes in no one. An ended space's is the list as it stood.
func (wk *Wiki) entriesSaid(p Place) string {
	sp, ok := wk.Space(p.Name)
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

// WhoOpens: who can open an upload of owner, in words for a tool's answer:
// everyone for the main space's while its everyone is in it, else who is
// in it, no one for a place that keeps none (no
// one's: UploadPath refuses it before anything is said).
func (wk *Wiki) WhoOpens(owner Place) string {
	switch owner.Kind {
	case place.OfEveryone:
		if !wk.everyoneIn(owner) {
			return "the space " + wk.mainTitle() + "'s: only who is in it can open it"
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
func (wk *Wiki) ListSpacesReached(user Asker) []string {
	var out []string
	if wk.seesTasksAt(user, place.Everyone()) {
		out = append(out, tasksyntax.AddressMain)
	}
	if wk.hasPrivate(user) {
		out = append(out, tasksyntax.AddressPrivate)
		for _, o := range wk.TaskFiles.Owners(user) {
			if _, ok := o.Space(); ok && wk.seesTasksAt(user, wk.OwnerPlace(o)) {
				out = append(out, PlaceName(wk.OwnerPlace(o)))
			}
		}
	}
	for _, p := range wk.SpacePlaces(user) {
		if wk.seesTasksAt(user, p) {
			out = append(out, PlaceName(p))
		}
	}
	return out
}

// PlaceName: a place as in: names it: main (the main space and the wiki's
// guide), private (a user's personal space), private/<name> (another
// private space of theirs, which in:private takes in too) or the space's
// name; "" for no one's.
func PlaceName(p Place) string {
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
func SpaceKey(p Place) string {
	if p.Kind == place.OfSpace {
		return p.Name
	}
	return ""
}

// placeIcon: the sign of a place that isn't everyone's, as a page, a task
// or a search result carries it: 🔒 a user's own, 👥 a group's; "" for any
// other.
func placeIcon(p Place) string {
	switch p.Kind {
	case place.OfUser:
		return "🔒"
	case place.OfSpace:
		return "👥"
	}
	return ""
}

// placeMark: the mark a page in a place that isn't everyone's carries beside
// its name, and what it says: 🔒 for the user's own private page, 👥 and
// the space's title (SpaceTitle) for a made space's and for the main
// space's while its everyone isn't in it ("dev: anna, bo and carol see this
// page", "Wiki: alice and dana see this page"; a large space is said by its
// number), its list by role where an entry of it reads ("Handbook:
// everyone reads, @hr writes": whoReadsWrites). A list that can't be read
// takes in no one, and is said so ("nobody sees this page").
func (wk *Wiki) placeMark(p Place) (icon, title string) {
	switch p.Kind {
	case place.OfUser:
		return "🔒", wk.privateTitle(p) + ": only you see this page"
	case place.OfEveryone:
		if wk.everyoneIn(p) {
			return "", ""
		}
	case place.OfSpace:
	default:
		return "", ""
	}
	if who, ok := wk.whoReadsWrites(p); ok {
		return "👥", wk.SpaceTitle(p) + ": " + who
	}
	return "👥", wk.SpaceTitle(p) + ": " + wk.WhoSees(p) + " this page"
}

// Mark is the mark beside the title of a page (PageMark): the space's
// title, its home and what the mark says; Label "" for no mark. The page
// view draws 🔒 for a page of the user's own (MarkedAs), 👥 for any other.
type Mark struct{ Label, Href, Title string }

// PageMark: the mark beside the title of the page slug, of a made space,
// of the main space while its everyone isn't in it, or of a private space
// besides the personal one (placeMark), by its label (MarkLabel) and
// leading to its home; none for any other page (the personal space's lock
// stands alone). Asked only for a page its asker user reads, which is in
// the space. A made space whose list so far takes in user alone says so
// ("Recipes: only you so far"), from who it takes in (PlaceSeers), however
// the list is written.
func (wk *Wiki) PageMark(slug string, user Asker) Mark {
	p := wk.PlaceOf(slug)
	icon, title := wk.placeMark(p)
	if icon == "" || p.Kind == place.OfUser && p.Space == "" {
		return Mark{}
	}
	if p.Kind == place.OfSpace && slices.Equal(wk.PlaceSeers(p), []string{user.Name}) {
		title = wk.SpaceTitle(p) + ": only you so far"
	}
	return Mark{wk.MarkLabel(p, user), HomeURL(p), title}
}

// MarkedAs: a place as the templates and the browser's code are told it,
// which draw its mark themselves (the page view, the page list, the page
// menu, a link to a new page): private for a user's own (🔒), group the
// group's name for a group's (👥, and its home's link); neither for
// everyone's, a task's or no one's. And in, what search's in: names it
// (PlaceName), by which the page list's Where filters.
func MarkedAs(p Place) (private bool, group, in string) {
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
type Choice struct{ Value, Label string }

// PrivateWhere: search's Where rows of the private spaces of user besides
// the personal one (whose row is Private): each its in: (private/<name>,
// PlaceName) and its label (MarkLabel). None where they have no Private.
func (wk *Wiki) PrivateWhere(user Asker) []Choice {
	var out []Choice
	for _, p := range wk.PrivatePlaces(user) {
		if p.Space != "" {
			out = append(out, Choice{PlaceName(p), wk.MarkLabel(p, user)})
		}
	}
	return out
}

// NewFrom: how a link to a new page says where it was (?from=…, read back
// by NewFromRE in private.go): "private" on one of the user's private
// pages, "private:<name>" on a page of their private space name,
// "group:<name>" on a group's.
func NewFrom(source Place) string {
	if g := source.Group(); g != "" {
		return "group:" + g
	}
	if source.Kind == place.OfUser && source.Space != "" {
		return "private:" + source.Space
	}
	return "private"
}

// LinkMark: the class and title of a link to a page kept at p that not
// every reader of the page it is on sees (render.go wikilinker): a group's
// names the group; any other is private to whoever sees it.
func LinkMark(p Place) (class, title string) {
	if p.Kind == place.OfSpace {
		return "wikilink wikilink-group", ` title="Links to a page of @` + p.Name + `: others see plain text"`
	}
	return "wikilink wikilink-private", ` title="Links to a private page: others see plain text"`
}

// folderLabel: the folder dir, p's folder or one inside it, as it is named
// to whoever's place it is (a search result's line, the folders a note can
// be filed in): "🔒 Private" and "🔒 Private/notes" in a user's own, "👥
// dev" and "👥 dev/specs" in a group's; dir as it is anywhere else.
func (wk *Wiki) folderLabel(p Place, dir string) string {
	switch p.Kind {
	case place.OfUser:
		return "🔒 " + wk.privateTitle(p) + strings.TrimPrefix(dir, p.Folder())
	case place.OfSpace:
		return "👥 " + p.Name + strings.TrimPrefix(dir, p.Folder())
	}
	return dir
}

// Crumb is a breadcrumb's step: a label and, unless it is where you are, a
// link; Folder for one of the folders a view is in, which a narrow row
// may leave out (js/chrome.js).
type Crumb struct {
	Label, Href string
	Folder      bool
}

// PlaceCrumb: the first crumb of a page kept at p, in its folder, for user
// (buildBreadcrumb): the place itself, by its sign (placeIcon) and label
// (MarkLabel), where they see it: "🔒 Private" in their personal space,
// "🔒 Journal" in another private one, "👥 Dev team" in a space they are
// in, its Href the web's to set (the place's folder view). ok false
// anywhere else: the page's folders are crumbs as in the wiki.
func (wk *Wiki) PlaceCrumb(p Place, user Asker) (Crumb, bool) {
	if icon := placeIcon(p); icon != "" && wk.Sees(p, user) {
		return Crumb{Label: icon + " " + wk.MarkLabel(p, user)}, true
	}
	return Crumb{}, false
}

// homeText: what a place's home page (Place.Home) holds when Zonewiki
// makes it: a user's private home's text, a group's (which asks what the
// group is for), and for any other a heading alone.
func homeText(p Place) string {
	switch p.Kind {
	case place.OfUser:
		return privateHomeText
	case place.OfSpace:
		return GroupHomeText(p.Name)
	}
	return "# Home\n\n"
}

// namesOr: names in a row, the first most of them and how many more
// ("anna, bo and 12 others"), the value of a text's %s: the names alone
// are no words of any language and stay a tasksyntax.NameList, the more a text of the
// catalog. No names are none ("").
func namesOr(names []string, most int) fmt.Stringer {
	if len(names) > most {
		return msgNamesAndOthers.With(strings.Join(names[:most], ", "), len(names)-most)
	}
	return tasksyntax.NameList(strings.Join(names, ", "))
}

// namesAnd: names in a row, the last after "and" ("@dev and bob", "anna,
// bo and carol"), one name as it is.
func namesAnd(names []string) fmt.Stringer {
	if len(names) == 1 {
		return tasksyntax.NameList(names[0])
	}
	return msgNamesAnd.With(tasksyntax.NameList(strings.Join(names[:len(names)-1], ", ")), tasksyntax.NameList(names[len(names)-1]))
}
