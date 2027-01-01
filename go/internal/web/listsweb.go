// A list in the browser: its dialogs and routes (new, rename, delete,
// pin, follow, share, For) and a tag's rename. The route table is in
// routes.go.

package web

import (
	"cmp"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// newListDialog: New list…'s For, of the spaces the user may make a list
// in (v.NewListPlaces), starting with the view's (a list's space, list;
// else the main space).
// Back from a refusal, with the name and the place alone, what they are
// refused for is said again here, of a place its select offers (and then
// has chosen), read as CreateListOp takes it (newListPlace: private:<space>
// one of the user's private spaces, never the main space); a link may open
// it on a space (?newlist_for=@dev).
func (sv *Server) newListDialog(rq *shared.Req, q url.Values, v *tasksPageView, list *wiki.ListInfo) {
	view := ""
	if list != nil {
		view = listFor(*list)
	}
	v.NewListFor = newListFor(v.NewListPlaces, view)
	if q.Has("newlist_for") || q.Has("newlist_name") {
		v.NewListOpen = true
		_, _, known := newListPlace(q.Get("newlist_for"))
		if place := forValue(q.Get("newlist_for")); !known || !newListOffers(v.NewListPlaces, place) && v.Users {
			v.NewListError = msgPlaceNotOffered
		} else {
			v.NewListFor = place
			if q.Has("newlist_name") {
				private, group, _ := newListPlace(place)
				v.NewListError, _ = listAsk(sv.wk.Tasks.CheckNewList(rq.Who(), v.NewListName, private, group), "", "")
			}
		}
	}
}

// tagMenuOf: of the view of every place (all) filtered by one tag
// (?tag=<one tag>), the tag's Rename… in the menu, and what the rename
// just made left (renamed=, kept=, and kept_tabs=, which sharing mode
// doesn't say).
func (sv *Server) tagMenuOf(rq *shared.Req, q url.Values, v *tasksPageView, place string) {
	if tags := taskmodel.CleanTags([]string{q.Get("tag")}); place == "all" && len(tags) == 1 && !strings.ContainsAny(tags[0], ",|") {
		v.Tag = tags[0]
		v.RenameName = tasklogic.FirstNonEmpty(q.Get("rename_name"), v.Tag)
		v.SettingsKept = sv.tagSettingsKept(rq, v)
		kept, err := strconv.Atoi(q.Get("kept_tabs"))
		if err != nil || rq.Sharing {
			kept = 0 // nothing said
		}
		v.RenamedInPart = pages.TagRenamedInPartSaid(storage.LeftWhy(q.Get("renamed")), q.Has("kept"), kept)
		if q.Has("rename_name") {
			v.RenameError, v.RenameMerge = sv.tagRenameAsk(rq.Who(), v.Tag, q.Get("rename_name"), q.Get("refused"))
		}
	}
}

// tagSettingsKept: how many settings a rename of v.Tag would leave, for its
// dialog: asked for who is offered the rename alone, so none in sharing
// mode. Where it can't be known the dialog says nothing of it, and the
// rename itself refuses.
func (sv *Server) tagSettingsKept(rq *shared.Req, v *tasksPageView) int {
	if !v.Write || rq.Sharing {
		return 0
	}
	n, err := sv.wk.Content.TagSettingsKept(rq.Who(), v.Tag)
	if err != nil {
		oplog.Logf("what a rename of tag #%s would leave: %v", v.Tag, err)
	}
	return n
}

// listReadsWhy: why user, who sees the list l, writes nothing in it, in
// the words a page of its place says (MayWriteTasksAt: WriteRefused, as
// ReadOnlyWhy): its space is archived or ended, they read it alone; ""
// where they write there.
func (sv *Server) listReadsWhy(user asker.Asker, l wiki.ListInfo) string {
	if err := sv.wk.Access.MayWriteTasksAt(user, sv.wk.Access.OwnerPlace(l.Owner)); err != nil {
		return err.Error()
	}
	return ""
}

// listMenuOf: the part of v that a list's view has: the list, what its
// settings offer the user and its dialogs (q: one back from a refusal or a
// question, with the names it was of alone: what they are refused for or
// ask is said again here, so no words of a request are shown, and a yes is
// to the question shown, shared.ConfirmValue). A dialog opens on a place or
// a list its select offers, chosen there as the yes names it, so what it
// says is of what its button sends; on any other it says so alone.
func (sv *Server) listMenuOf(rq *shared.Req, q url.Values, v *tasksPageView, list *wiki.ListInfo) {
	v.List = list
	v.Manage = sv.wk.Access.CanManageList(rq.Who(), *list)
	v.WritesList, v.ReadsAlone = sv.wk.Access.CanWriteList(rq.Who(), *list), sv.listReadsWhy(rq.Who(), *list)
	v.Members = sv.wk.Access.ListMembersTo(*list, rq.Who())
	sv.listPlaceDialogs(rq, q, v, list)
	sv.listOwnChoices(rq, v, list)
	if q.Has("unpinned") && sv.leftUnpinned(rq, list.Ref) {
		v.Unpinned = listUnpinned
	}
	sv.listOpenCounts(rq, v, list)
	v.LeftOut = list.LeftOut() && list.Private() && sv.wk.Tasks.HasMine(rq.Who())
	sv.listDeleteChoices(rq, v, list)
	if q.Has("delete_to") {
		sv.listDeleteBack(rq, q, v, list)
	}
}

// listPlaceDialogs: Who sees…, Rename… and Make shared… of a list's settings, back
// from a refusal or a question as q says.
func (sv *Server) listPlaceDialogs(rq *shared.Req, q url.Values, v *tasksPageView, list *wiki.ListInfo) {
	v.ForValue = "group:" + list.Group()
	if place, ok := offeredFor(q.Get("for_to"), v.Groups, false); !ok {
		v.ForError = msgPlaceNotOffered
	} else if q.Has("for_to") {
		v.ForValue = place
		_, group := placeField(place)
		v.ForError, v.ForConfirm = listAsk(sv.wk.Tasks.CheckListPlace(rq.Who(), list.Ref, group), placeName(group), q.Get("refused"))
	}
	v.ListRenameName = tasklogic.FirstNonEmpty(q.Get("rename_name"), list.Name)
	if q.Has("rename_name") {
		v.ListRenameError, _ = listAsk(sv.wk.Tasks.CheckListRename(rq.Who(), list.Ref, q.Get("rename_name")), "", q.Get("refused"))
	}
	if place, ok := offeredFor(q.Get("share_for"), v.Groups, false); !ok {
		v.ShareError = msgPlaceNotOffered
	} else if q.Has("share_for") {
		v.ShareFor = place
		_, group := placeField(place)
		v.ShareError, v.ShareConfirm = listAsk(sv.wk.Tasks.CheckShareList(rq.Who(), list.Ref, group), placeName(group), q.Get("refused"))
	}
}

// listOwnChoices: whether the user follows the list (in a team, of a list
// not private), whether its unassigned tasks are in their My tasks, and
// whether they pinned it.
func (sv *Server) listOwnChoices(rq *shared.Req, v *tasksPageView, list *wiki.ListInfo) {
	if !list.Private() && sv.team(sv.wk.Store.Settings(), rq.Who().Name) {
		v.Follow = -1
		if sv.wk.Shared.WatchesOf(rq.Who().Name).Lists[shared.ListFollowKey(list.Owner, list.Name)] != "" {
			v.Follow = 1
		}
	}
	if sv.wk.Tasks.HasMine(rq.Who()) && sv.wk.Tasks.OffersMineUnassigned(*list) {
		v.MineUnassigned = map[bool]int{true: 1, false: -1}[list.MineUnassigned]
	}
	if sv.mayPinLists(rq) {
		pinned := slices.ContainsFunc(sv.wk.Tasks.PinnedListsFor(rq), func(l wiki.ListInfo) bool { return l.Ref == list.Ref })
		v.Pin = map[bool]int{true: 1, false: -1}[pinned]
	}
}

// listOpenCounts: how many open tasks the list has: Delete… offers to close
// them; and of a shared list's, in a team, how many no one has: its backlog.
func (sv *Server) listOpenCounts(rq *shared.Req, v *tasksPageView, list *wiki.ListInfo) {
	assigns := !list.Private() && sv.team(sv.wk.Store.Settings(), rq.Who().Name)
	for _, t := range sv.wk.Tasks.OpenTasksFor(rq) {
		if t.List == list.Name && t.Owner == list.Owner {
			v.OpenInList++
			if assigns && (t.Assignee == "" || sv.wk.Tasks.AssigneeGone(t)) {
				v.Unassigned++
			}
		}
	}
}

// listDeleteChoices: where the list's tasks can go when it is deleted.
func (sv *Server) listDeleteChoices(rq *shared.Req, v *tasksPageView, list *wiki.ListInfo) {
	// Where a deleted list's tasks go when no list is named: a private
	// list's to the Inbox, a shared one's to the #general of its own
	// place, where that can be (GeneralFor): none when it is that list.
	var general wiki.ListInfo
	if !list.Private() {
		general, v.DeleteToGeneral = sv.wk.Tasks.GeneralFor(list.Owner)
		v.DeleteToGeneral = v.DeleteToGeneral && general.Ref != list.Ref
		v.DeleteGeneral = general.Ref
	}
	// Where its tasks can go when it is deleted: the other lists the user
	// writes, a private list's own kind first, then those of its own place.
	for _, ref := range tasksyntax.SortedKeys(sv.wk.Tasks.TaskListsFor(rq)) {
		if o := sv.wk.Tasks.TaskListsFor(rq)[ref]; o.Ref != list.Ref && (list.Private() || !o.Private()) && sv.wk.Access.CanWriteList(rq.Who(), o) &&
			!(v.DeleteToGeneral && o.Ref == general.Ref) {
			v.MoveTo = append(v.MoveTo, o)
		}
	}
	slices.SortStableFunc(v.MoveTo, func(a, b wiki.ListInfo) int {
		return cmp.Or(cmp.Compare(btoi(a.Private() != list.Private()), btoi(b.Private() != list.Private())),
			cmp.Compare(btoi(a.Owner != list.Owner), btoi(b.Owner != list.Owner)))
	})
}

// listDeleteBack: Delete… back with the list its tasks were to go to, as
// the select names it (its ref; "": the option of no list, which the
// select has as the template says).
func (sv *Server) listDeleteBack(rq *shared.Req, q url.Values, v *tasksPageView, list *wiki.ListInfo) {
	to, ok := "", list.Private() || !v.Users || v.DeleteToGeneral || len(v.MoveTo) == 0
	if tasksyntax.CleanList(q.Get("delete_to")) != "" {
		l, found := tasksyntax.ResolveList(q.Get("delete_to"), sv.wk.Tasks.TaskListsFor(rq))
		to, ok = l.Ref, found && slices.ContainsFunc(v.MoveTo, func(o wiki.ListInfo) bool { return o.Ref == l.Ref })
	}
	if !ok {
		v.DeleteError = msgListNotOffered
	} else {
		v.DeleteTo, v.DeleteClose = to, q.Get("delete_close") != ""
		v.DeleteError, v.DeleteConfirm = listAsk(sv.wk.Tasks.CheckListDelete(rq.Who(), list.Ref, to, v.DeleteClose), to, q.Get("refused"))
	}
}

// listAsk: what a list dialog back from a refusal or a question says
// again, from err, what its operation's check answers of the names the
// redirect carried: the refusal or the question, and the yes to a question
// the form sends (AskError.Confirm of name, what it is a yes to, and the
// question). A refusal only the landing knew comes back as its code (code,
// the request's refused: landingRefusedSaid), said before a question or a
// refusal of the names, or alone where they refuse nothing now or the
// check fails (else said as comebackOf says a failure). A change that
// changes nothing, a list that isn't there or isn't theirs (never sent
// back to the dialog) say nothing.
func listAsk(err error, name, code string) (said, confirm string) {
	pe, refused := refusal.RefusalOf(err)
	if refused && (pe.Kind == refusal.RefusedUnchanged || pe.Kind == refusal.RefusedNotFound || pe.Kind == refusal.RefusedReadOnly) {
		return "", ""
	}
	c := comebackOf(err, name, code)
	if refused { // of the names: the landing's before it
		c.Refused = landingRefusedSaid(code) + " " + c.Refused
	}
	return strings.TrimSpace(c.Refused + " " + c.Ask), c.Confirm
}

// What a dialog back with a place or a list its select doesn't offer says,
// beside the select as it is unasked: of no place or list in particular,
// so it says nothing of the one the select has chosen.
const (
	msgPlaceNotOffered = "That is none of the places to choose from: choose one of these"
	msgListNotOffered  = "Its tasks can't go there: choose one of these"
)

// offeredFor: the For a dialog (New list…, Who sees…, Make shared…) came
// back with, as its select names it (forValue), and whether the select
// offers it: everyone, one of groups, "private" where private is offered.
// The dialog says its refusal or its question of one it offers alone,
// chosen there, so what it says is of the place its button sends.
func offeredFor(v string, groups []string, private bool) (string, bool) {
	switch place := forValue(v); place {
	case "":
		return place, true
	case "private":
		return place, private
	default:
		return place, slices.Contains(groups, strings.TrimPrefix(place, "group:"))
	}
}

// listPlace: a space New list… offers to make the list in, as its For
// names it (For: "" the main space, "group:<space>", "private") and says it
// (Label).
type listPlace struct {
	For   string `json:"for"`
	Label string `json:"label"`
}

// newListPlaces: the spaces user may make a list in, New list…'s For, each
// asked of its place (MayPutAt: they see its tasks and write there), never
// of the account's role: the main space, the made spaces they are in (by
// their titles), their own. A space they aren't in is never among them.
func (sv *Server) newListPlaces(user asker.Asker) []listPlace {
	var out []listPlace
	if sv.wk.Access.MayPutAt(user, taskmodel.SharedOwner()) == nil {
		out = append(out, listPlace{"", access.WhoSeesText(sv.wk.Access.MainLabel(user), false)})
	}
	groups := sv.wk.Access.NewListSpaces(user)
	labels := sv.spaceLabels(user, groups)
	for _, g := range labelled(groups, labels) {
		out = append(out, listPlace{"group:" + g, access.WhoSeesText(labels[g], false)})
	}
	if sv.wk.Access.PrivateFolder(user) != "" && !sv.wk.Access.LacksPrivate(user) && sv.wk.Access.MayPutAt(user, sv.wk.Tasks.InboxOwner(user)) == nil {
		out = append(out, listPlace{"private", "Only you"})
	}
	return append(out, sv.privateListPlaces(user)...)
}

// privateListPlaces: user's private spaces besides the personal one where
// they may make a list (NewListPrivateSpaces), as New list…'s For names
// them (private:<space>) and says them, as the Private menu does
// ("🔒 Journal: only you").
func (sv *Server) privateListPlaces(user asker.Asker) []listPlace {
	var out []listPlace
	for _, sp := range sv.wk.Tasks.NewListPrivateSpaces(user) {
		out = append(out, listPlace{privateFor + sp.Value, access.WhoSeesText("🔒 "+sp.Label, true)})
	}
	return out
}

// newListFor: what New list…'s For starts with, of places: the space of the
// view it was opened from (view, a For: the Tasks page of a space's list,
// the page of an embed) where the user may make a list there, else the
// main space, else their own, else the first space offered.
func newListFor(places []listPlace, view string) string {
	for _, want := range []string{view, "", "private"} {
		if newListOffers(places, want) {
			return want
		}
	}
	if len(places) > 0 {
		return places[0].For
	}
	return ""
}

// newListOffers: places offers the For place.
func newListOffers(places []listPlace, place string) bool {
	return slices.ContainsFunc(places, func(p listPlace) bool { return p.For == place })
}

// listFor: the For of the space the list l is in (private:<space> for a
// private space's).
func listFor(l wiki.ListInfo) string {
	if private, space := tasksyntax.NewListPlace(l.Owner); private && space != "" {
		return privateFor + space
	}
	if l.Private() {
		return "private"
	}
	if g := l.Group(); g != "" {
		return "group:" + g
	}
	return ""
}

// homeFor: the For of the space home names as an address does (ListSpace:
// main, private, private/<space> one of the user's private spaces, a
// space's name; "" where there is no page: the main space).
func homeFor(home string) string {
	switch home {
	case "", "main":
		return ""
	case "private":
		return "private"
	}
	if word, space, ok := strings.Cut(home, "/"); ok && word == "private" {
		return privateFor + space
	}
	return "group:" + home
}

// placeName: what Who sees…'s yes names of the place group says: the group
// ("group:dev"), or everyone.
func placeName(group string) string {
	if g := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(group)), "@"); g != "" {
		return "group:" + g
	}
	return "everyone"
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// listBack: where a list's dialog goes back to with its refusal: the
// list's view with the dialog's params (name → value).
func listBack(w http.ResponseWriter, r *http.Request, ref string, params ...string) {
	back := tasksyntax.ListHref(ref)
	for i := 0; i+1 < len(params); i += 2 {
		back += "&" + params[i] + "=" + url.QueryEscape(params[i+1])
	}
	http.Redirect(w, r, back, http.StatusFound)
}

// renameTagRoute: the Rename tag… dialog of /tasks?tag=<tag>. A refusal
// goes back to the dialog with the name alone, and a new name in use there
// with the offer to merge, both said again from it (tagRenameAsk), one its
// landing alone knows by its code (landingRefusals), one of a file git
// ignores answered itself (saidItself). One made in part goes to the new
// tag's view, which says so (tagRenamedTo). merge: the yes to that offer, of
// that name (shared.ConfirmValue).
func (sv *Server) renameTagRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	tag, name := r.PostFormValue("tag"), strings.TrimSpace(r.PostFormValue("new_name"))
	back := "/tasks?tag=" + url.QueryEscape(strings.TrimLeft(strings.TrimSpace(tag), "#"))
	merge := false
	if yes := r.PostFormValue("merge"); yes != "" {
		_, offer := sv.tagRenameAsk(userOf(r), tag, name, "")
		merge = offer != "" && yes == offer
	}
	done, err := sv.wk.Content.RenameTagOp(ph, userOf(r), tag, name, merge, "")
	if done != nil && sharingOn(r) {
		done.SettingsKept = 0 // no number on a shared screen, its address neither (tagMenuOf)
	}
	if err != nil {
		pe, ok := refusal.RefusalOf(err)
		switch {
		case saidItself(w, err):
		case !ok:
			writeFailed(w, r, err)
		case pe.Kind == refusal.RefusedUnchanged:
			http.Redirect(w, r, back, http.StatusFound)
		default:
			http.Redirect(w, r, back+"&rename_name="+url.QueryEscape(name)+landingRefusedArg(err), http.StatusFound)
		}
		return
	}
	http.Redirect(w, r, tagRenamedTo(name, done.InPart, done.Kept, done.SettingsKept), http.StatusFound)
}

// tagRenamedTo: where a tag's rename to name goes when made: the tag's
// view, with renamed=<inPart> where it was made in some spaces only,
// kept=1 where the user can't change all they see of it, and kept_tabs=<how
// many> where settings they see keep the old tag (tagMenuOf says so there).
func tagRenamedTo(name string, inPart storage.LeftWhy, kept bool, settings int) string {
	to := "/tasks?tag=" + url.QueryEscape(strings.TrimLeft(name, "#"))
	if inPart != "" {
		to += "&renamed=" + url.QueryEscape(string(inPart))
	}
	if kept {
		to += "&kept=1"
	}
	if settings > 0 {
		to += "&kept_tabs=" + strconv.Itoa(settings)
	}
	return to
}

// tagRenameAsk: the tag's rename dialog's refusal of the name it came back
// with, said again (renameTagRoute sends the name alone); a name in use
// with the offer to merge, and merge the yes to it the form sends
// (shared.ConfirmValue of the name and the offer), which renameTagRoute asks
// again before it merges. A refusal only the landing knew (code, the
// request's refused) is said before the offer, or where the name is refused
// nothing now; a check that failed as comebackOf says it.
func (sv *Server) tagRenameAsk(user access.Asker, tag, name, code string) (refused, merge string) {
	_, err := sv.wk.Content.CheckTagRename(user, tag, name, false)
	pe, ok := refusal.RefusalOf(err)
	switch {
	case !ok:
		return comebackOf(err, name, code).Refused, ""
	case pe.Kind == refusal.RefusedUnchanged:
		return landingRefusedSaid(code), ""
	case pe.Kind == refusal.RefusedExists:
		return strings.TrimSpace(landingRefusedSaid(code) + " " + pe.Text()), shared.ConfirmValue(name, pe.Text())
	}
	return pe.Text(), ""
}

// saidSaved: err is of a write that was saved, in part or not committed
// (landingSaid), and is answered as such, a 500, the error in the log: asked
// before a refusal, which may be of what else failed.
func saidSaved(w http.ResponseWriter, r *http.Request, err error) bool {
	said, ok := landingSaid(err)
	if ok {
		oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, said, http.StatusInternalServerError)
	}
	return ok
}

// listRefused answers a list operation's refusal or question: one the
// dialog can say goes back to the list's view with what it was of (params:
// the dialog's names and values, with the code of one its landing alone
// knows, landingRefusals; never the message, which the view says again from
// them, listMenuOf), a list that isn't there is a 404, a
// viewer's a 403; anything else failed. One the dialog can't say is answered
// itself (saidItself), and an operation that was saved is said so first
// (saidSaved): its dialog may be of a list that is no more.
func listRefused(w http.ResponseWriter, r *http.Request, err error, ref string, params ...string) {
	if saidItself(w, err) || saidSaved(w, r, err) {
		return
	}
	pe, ok := refusal.RefusalOf(err)
	switch {
	case errors.As(err, new(*shared.AskError)):
		listBack(w, r, ref, params...)
	case !ok:
		writeFailed(w, r, err)
	case pe.Kind == refusal.RefusedUnchanged:
		listBack(w, r, ref)
	case pe.Kind == refusal.RefusedNotFound, pe.Kind == refusal.RefusedReadOnly:
		pageFailed(w, r, err)
	default:
		if code := landingRefusedCode(err); code != "" {
			params = append(params, "refused", code)
		}
		listBack(w, r, ref, params...)
	}
}

// newListRoute: the New list… dialog of /tasks (its ⋯ menu), and Create it
// under an embed of a list that isn't there. The new list is pinned for who
// made it (pin=0: not; no dialog sends that) and opens; a refusal
// that another name would mend goes back to the dialog with the name and
// the place alone, which the page says the refusal again from. A list made
// whose pin failed is said as the task API says it (landingSaid, a 500),
// before why the pin did; one made without its pin, by the list's view
// (unpinned=1, listUnpinned).
func (sv *Server) newListRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	user := userOf(r)
	place := r.PostFormValue("for")
	if r.PostFormValue("private") != "" {
		place = "private"
	}
	private, group, known := newListPlace(place)
	pin := r.PostFormValue("pin") != "0"
	ref, err := sv.wk.Tasks.CreateListOp(ph, user, name, private, pin, group, "", sv.linedLists(r))
	if saidSaved(w, r, err) {
		return
	}
	if err != nil {
		if pe, ok := refusal.RefusalOf(err); ok && (pe.Kind == refusal.RefusedInvalid || pe.Kind == refusal.RefusedExists) {
			if known {
				place = forValue(place)
			}
			http.Redirect(w, r, "/tasks?newlist_name="+url.QueryEscape(name)+"&newlist_for="+url.QueryEscape(place), http.StatusFound)
			return
		}
		pageFailed(w, r, err)
		return
	}
	to := tasksyntax.ListHref(ref)
	if pin && sv.leftUnpinned(sv.newReq(r), ref) {
		to += "&unpinned=1"
	}
	http.Redirect(w, r, to, http.StatusFound)
}

// leftUnpinned: the list ref, just made to be pinned, isn't, though its user
// has pins (one without a private folder has none): their pins, or what has a
// line, couldn't be read (CreateListOp).
func (sv *Server) leftUnpinned(rq *shared.Req, ref string) bool {
	return sv.wk.Tasks.OwnRegistryRefused(rq.Who()) == nil &&
		!slices.ContainsFunc(sv.wk.Tasks.PinnedListsFor(rq), func(l wiki.ListInfo) bool { return l.Ref == ref })
}

// listUnpinned: what is said of a list leftUnpinned.
const listUnpinned = "The list is made, but not pinned: some of your lists, or the file with your pins, couldn't be read."

// pinOrderRoute: the pinned lists in a new order (the row's pills or the rows
// of the sidebar's edit mode, dragged: js/listsrow.js): every list field a ref,
// in the order wanted; shown and drawn as pinListRoute's.
func (sv *Server) pinOrderRoute(w http.ResponseWriter, r *http.Request) {
	if !formRead(w, r) {
		return
	}
	drawn := r.PostFormValue("drawn") != ""
	if err := sv.wk.Tasks.PinOrderOp(userOf(r), r.PostForm["list"], r.PostForm["shown"]...); err != nil {
		listPinFailed(w, r, err, drawn)
		return
	}
	if drawn {
		sv.pinnedLists(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// renameListRoute: a list's Rename… dialog (/tasks?list=<ref>).
func (sv *Server) renameListRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	ref, name := tasksyntax.CleanList(r.PostFormValue("list")), strings.TrimSpace(r.PostFormValue("new_name"))
	done, err := sv.wk.Tasks.RenameListOp(ph, userOf(r), ref, name, "")
	if err != nil {
		listRefused(w, r, err, ref, "rename_name", name)
		return
	}
	http.Redirect(w, r, tasksyntax.ListHref(done.Ref), http.StatusFound)
}

// deleteListRoute: a list's Delete… dialog: its tasks go to another list
// (to) or to none; share: a private list's tasks may become shared so;
// close: its open tasks are closed as won't do.
func (sv *Server) deleteListRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	ref, to := tasksyntax.CleanList(r.PostFormValue("list")), tasksyntax.CleanList(r.PostFormValue("to"))
	wontDo := r.PostFormValue("close") != ""
	// confirm: the yes to the question the dialog put of that list (its
	// tasks to another space: who will see them, who no longer will), its
	// digest with it: a yes to another list is none, and one to a question
	// changed since asks again. With no list named nothing is asked.
	yes := shared.ConfirmedDigest(r.PostFormValue("confirm"), to)
	_, err := sv.wk.Tasks.DeleteListOp(ph, userOf(r), ref, to, wontDo, yes, "")
	if err != nil {
		// Back with the list chosen and the boxes alone: the dialog says the
		// refusal or the question again from them (listMenuOf).
		params := []string{"delete_to", to}
		if wontDo {
			params = append(params, "delete_close", "1")
		}
		listRefused(w, r, err, ref, params...)
		return
	}
	if to != "" {
		http.Redirect(w, r, tasksyntax.ListHref(to), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/tasks", http.StatusFound)
}

// placeField: a list's place as a dialog's For says it, as the New page's
// does: "private" (only you), "group:<g>" (a group's members; "@<g>" too),
// anything else everyone.
func placeField(v string) (private bool, group string) {
	switch v = strings.TrimSpace(v); {
	case v == "private":
		return true, ""
	case strings.HasPrefix(v, "group:"):
		return false, strings.TrimPrefix(v, "group:")
	case strings.HasPrefix(v, "@"):
		return false, strings.TrimPrefix(v, "@")
	}
	return false, ""
}

// newListPlace: New list…'s For (placeField's words, "main" for the
// main space as an address names it, and "private:<space>" for a private
// space of the asker's) as CreateListOp takes it, and whether it is one:
// any other, a group: or @ of no space's name among them, names no space
// (wiki.NoSpace), and is refused as a space one isn't in is, never made a
// list of the main space. Whether a private space is the asker's is
// CreateListOp's to say (a name of none is refused, never their own list).
func newListPlace(v string) (private bool, group string, known bool) {
	t := strings.TrimSpace(v)
	switch {
	case t == "" || t == "main":
		return false, "", true
	case t == "private":
		return true, "", true
	case strings.HasPrefix(t, privateFor) && strings.TrimSpace(t[len(privateFor):]) != "":
		return true, strings.TrimSpace(t[len(privateFor):]), true
	case strings.HasPrefix(t, "group:"), strings.HasPrefix(t, "@"):
		// A space's name, never none or everyone (the main space's is
		// "" or main alone).
		if _, group = placeField(t); !tasksyntax.NoSpaceName(group) {
			return false, group, true
		}
	}
	return false, tasksyntax.NoSpace(t), false
}

// privateFor starts New list…'s For of a private space ("private:journal").
const privateFor = "private:"

// forValue: a For as the dialog's select names it ("group:dev"), from a
// link's (?newlist_for=@dev: New list on a group's entry of Groups, or
// group:Dev).
func forValue(v string) string {
	if t := strings.TrimSpace(v); strings.HasPrefix(t, privateFor) {
		return strings.ToLower(t)
	}
	if private, g := placeField(v); private {
		return "private"
	} else if g = strings.ToLower(strings.TrimSpace(g)); g != "" {
		return "group:" + g
	}
	return ""
}

// listForRoute: a shared or group's list's Who sees it… dialog (its
// owners'): for everyone, or for a group of theirs (for: "group:<g>").
func (sv *Server) listForRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	ref := tasksyntax.CleanList(r.PostFormValue("list"))
	_, group := placeField(r.PostFormValue("for"))
	// confirm: the yes to the question the dialog put of that place (what
	// it would take out of others' sight), its digest with it.
	moved, err := sv.wk.Tasks.SetListPlaceOp(ph, userOf(r), ref, group, shared.ConfirmedDigest(r.PostFormValue("confirm"), placeName(group)), "")
	if err != nil {
		// Back with the place alone: the dialog says the refusal or the
		// question again from it (listMenuOf).
		listRefused(w, r, err, ref, "for_to", forValue(r.PostFormValue("for")))
		return
	}
	http.Redirect(w, r, tasksyntax.ListHref(moved.Ref), http.StatusFound)
}

// shareListRoute: a private list's Make shared… dialog: for everyone, or for
// a group of theirs (for: "group:<g>").
func (sv *Server) shareListRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	ref := tasksyntax.CleanList(r.PostFormValue("list"))
	_, group := placeField(r.PostFormValue("for"))
	// confirm: the yes to the question the dialog put of that place (who
	// will see the list, who no longer will), its digest with it.
	moved, err := sv.wk.Tasks.ShareListOp(ph, userOf(r), ref, group, shared.ConfirmedDigest(r.PostFormValue("confirm"), placeName(group)), "")
	if err != nil {
		listRefused(w, r, err, ref, "share_for", forValue(r.PostFormValue("for")))
		return
	}
	http.Redirect(w, r, tasksyntax.ListHref(moved.Ref), http.StatusFound)
}

// followListRoute: POST /tasks/follow-list: who asks follows the list
// (list), or with follow=0 no longer (FollowListOp); back to the list.
func (sv *Server) followListRoute(w http.ResponseWriter, r *http.Request) {
	if !formRead(w, r) {
		return
	}
	ref := tasksyntax.CleanList(r.PostFormValue("list"))
	if _, err := sv.wk.Tasks.FollowListOp(userOf(r), ref, r.PostFormValue("follow") != "0"); err != nil {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, tasksyntax.ListHref(ref), http.StatusFound)
}

// pinListRoute: a list's Pin and Unpin: pin is 1, first (its pill first) or 0.
// A form's goes back to the list; the sidebar's edit mode (drawn=1) gets what
// the pin changes of the page it is on (pinnedLists). shown: the lists ticked
// there, each a ref, which the first change pins with it (PinListOp); without
// them it is those with a line (linedLists). With view=all it is the line All
// tasks (1 or 0; PinAllTasksOp), and back to it.
func (sv *Server) pinListRoute(w http.ResponseWriter, r *http.Request) {
	if !formRead(w, r) {
		return
	}
	ref := tasksyntax.CleanList(r.PostFormValue("list"))
	drawn := r.PostFormValue("drawn") != ""
	pin, shown, back := r.PostFormValue("pin"), r.PostForm["shown"], tasksyntax.ListHref(ref)
	if len(shown) == 0 {
		shown = sv.linedLists(r)
	}
	change := func() error { return sv.wk.Tasks.PinListOp(userOf(r), ref, pin, shown...) }
	if r.PostFormValue("view") == "all" {
		back, change = "/tasks", func() error { return sv.wk.Tasks.PinAllTasksOp(userOf(r), pin) }
	}
	if err := change(); err != nil {
		listPinFailed(w, r, err, drawn)
		return
	}
	if drawn {
		sv.pinnedLists(w, r)
		return
	}
	http.Redirect(w, r, back, http.StatusFound)
}

// listPinFailed answers a change of the pinned lists that wasn't made: to the
// sidebar (drawn) in words it can say, and in the same where lists can't be read.
func listPinFailed(w http.ResponseWriter, r *http.Request, err error, drawn bool) {
	pe, refused := refusal.RefusalOf(err)
	switch {
	case drawn && refused && pe.Kind == refusal.RefusedNotFound:
		pinRefused(w, http.StatusNotFound, pinNoList)
	case errors.Is(err, taskfiles.ErrCorrupt):
		oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
		if !drawn {
			http.Error(w, pinListsUnread, http.StatusServiceUnavailable)
			return
		}
		pinRefused(w, http.StatusInternalServerError, pinListsUnread)
	default:
		pageFailed(w, r, err)
	}
}

// pinnedLists answers a change of the pinned lists with what it changes of the
// page it was made on (at, its path; place, the view of the tasks it shows): the
// template lists_drawn. It isn't the view last shown for it.
func (sv *Server) pinnedLists(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if place := r.PostFormValue("place"); sv.wk.Tasks.PlaceHrefFor(rq, place) != "" {
		rq.TasksPlace = place
	}
	onTasks := r.PostFormValue("at") == "/tasks"
	drawn := M{"Sharing": rq.Sharing, "Tasks": sv.newTasksLine(rq, onTasks)}
	if onTasks {
		mayPin := sv.mayPinLists(rq)
		if more, places := sv.taskSwitcher(rq, rq.TasksPlace); more != nil {
			drawn["Row"] = M{"More": more, "Places": places, "Reorder": mayPin}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(macro("lists_drawn", drawn)))
}

// pinNoList: the one answer for a list that isn't there or isn't theirs to see.
const pinNoList = "There is no such list among yours."

// pinListsUnread: why a change of the pinned lists wasn't kept.
const pinListsUnread = "Not saved: some of your lists, or the file with your pins, can't be read now. The wiki's log says why."

// mineUnassignedRoute: POST /tasks/mine-unassigned, a shared list's Show
// unassigned in My tasks (show=1) or no longer (0), in its settings, for who asks
// alone (SetMineUnassignedOp). Back to the list.
func (sv *Server) mineUnassignedRoute(w http.ResponseWriter, r *http.Request) {
	if !formRead(w, r) {
		return
	}
	ref := tasksyntax.CleanList(r.PostFormValue("list"))
	if err := sv.wk.Tasks.SetMineUnassignedOp(userOf(r), ref, r.PostFormValue("show")); err != nil {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, tasksyntax.ListHref(ref), http.StatusFound)
}
