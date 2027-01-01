// Making and revoking a share link in the browser: Share link… on a page's
// and a folder's menu (share_dialog in partials/share_dialog.html, wired by
// js/pagemenu.js) and the two routes behind it. What a link opens is
// shareweb.go's; who may do what is pages' to say (sharemake.go).

package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// shareMakeRoutes: there only while share links are switched on.
func (sv *Server) shareMakeRoutes(mux *http.ServeMux) {
	if !sv.wk.Store.Cfg.ShareLinks {
		return
	}
	mux.HandleFunc("POST /spaces/{space}/links", sv.writesPages(sv.shareMakeRoute))
	mux.HandleFunc("POST /spaces/{space}/links/{id}/revoke", sv.shareRevokeRoute)
}

// shareDialogView: the Share link… dialog. Unread: which links there are
// can't be told. Terms: how long one may hold.
type shareDialogView struct {
	pages.ShareOffer
	Unread bool
	Terms  []shareTerm
	// Made: the address just made, once; MadeID, Until: of its link, and the
	// day it ends; Here: it works on this computer only.
	Made, MadeID, Until string
	Here                bool
}

// shareTerm: a time a link may hold, and the day it would end.
type shareTerm struct {
	Days   int
	Until  string
	Chosen bool
}

// shareDialog: Share link… of t as rq's user is offered it; nil where it
// isn't: in sharing mode too, whose screen others watch.
func (sv *Server) shareDialog(rq *shared.Req, t pages.ShareTarget) *shareDialogView {
	if rq.Sharing {
		return nil
	}
	offer, err := sv.wk.Pages.ShareOfferTo(rq.User, t)
	if err != nil { // only who may be told of links gets it
		oplog.Logf("the share links of a page or folder can't be told: %v", err)
		return &shareDialogView{Unread: true}
	}
	if offer == nil {
		return nil
	}
	v := &shareDialogView{ShareOffer: *offer}
	for _, days := range []int{7, 30, 90} {
		v.Terms = append(v.Terms, shareTerm{days, sv.wk.Pages.ShareDay(sv.wk.Store.Now().Add(time.Duration(days) * 24 * time.Hour)), days == 30})
	}
	return v
}

// spacesShares gives each space of lists that rq's user manages its share
// links, for its Manage…, or that they can't be told. Nothing in sharing
// mode, as the dialog.
func (sv *Server) spacesShares(ctx context.Context, rq *shared.Req, lists ...[]spaceRow) {
	if rq.Sharing {
		return
	}
	var names []string
	for _, sp := range slices.Concat(lists...) {
		if sp.Manages {
			names = append(names, sp.Name)
		}
	}
	links, err := sv.wk.Pages.SpaceShares(ctx, rq.User, names)
	if err != nil { // only who manages a space gets it
		oplog.Logf("the share links into the spaces can't be listed on the Spaces page: %v", err)
	}
	for _, rows := range lists {
		for i := range rows {
			rows[i].Shares, rows[i].SharesUnread = links[rows[i].Name], err != nil && rows[i].Manages
		}
	}
}

// shareMakeRoute: POST /spaces/{space}/links: a share link to target, a page
// or (folder=1) a folder, for days. Answers with what the dialog then shows
// (share_said): the address, here alone and once, and the links there are.
func (sv *Server) shareMakeRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if sv.noGroupsHere(w, r) || !formRead(w, r, "target", "days") {
		return
	}
	rq := sv.newReq(r)
	if rq.Sharing {
		http.NotFound(w, r)
		return
	}
	t := pages.ShareTarget{Slug: r.PostFormValue("target"), Folder: r.PostFormValue("folder") == "1"}
	days, _ := strconv.Atoi(r.PostFormValue("days")) // 0 is refused as any other
	token, made, err := sv.wk.Pages.MakeShareOp(r.Context(), ph, userOf(r), r.PathValue("space"), t, days)
	if err != nil {
		shareNotMade(w, r, err)
		return
	}
	v := sv.shareDialog(rq, t)
	if v == nil || !v.Unread && !v.May { // it can't be shared any more since the link was written
		if err := sv.wk.Pages.RevokeShareOp(rq.User, r.PathValue("space"), made.ID); err != nil {
			serverError(w, r, fmt.Errorf("a share link just made, which shows nothing now, isn't known to be revoked: %v", err))
			return
		}
		http.Error(w, "No link was made: this can't be shared any more.", http.StatusConflict)
		return
	}
	v.Made, v.MadeID, v.Until = siteURL(sv.wk.Store.Settings().BaseURL, r, sharePath+token), made.ID, made.Until
	v.Here = thisComputerOnly(v.Made)
	var b bytes.Buffer
	if err := templates.ExecuteTemplate(&b, "share_said", v); err != nil {
		serverError(w, r, errors.New("the answer to a share link made can't be drawn")) // err may hold the address
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = b.WriteTo(w)
}

// shareNotMade answers why no link was made, in the words of a refusal.
func shareNotMade(w http.ResponseWriter, r *http.Request, err error) {
	pe, refused := refusal.RefusalOf(err)
	switch {
	case errors.Is(err, pages.ErrShareLinksPerHour):
		http.Error(w, fmt.Sprintf("You made %d share links in the last hour: try again later.", pages.ShareLinksPerHour), http.StatusTooManyRequests)
	case refused && pe.Kind == refusal.RefusedInvalid:
		http.Error(w, pe.Text(), http.StatusBadRequest)
	case refused:
		pageFailed(w, r, err)
	default:
		serverError(w, r, err)
	}
}

// shareRevokeRoute: POST /spaces/{space}/links/{id}/revoke: {"ok": true}
// once it is written that the link is ended.
func (sv *Server) shareRevokeRoute(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if sv.noGroupsHere(w, r) {
		return
	}
	err := sv.wk.Pages.RevokeShareOp(userOf(r), r.PathValue("space"), r.PathValue("id"))
	if _, refused := refusal.RefusalOf(err); refused {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
