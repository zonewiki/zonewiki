// The door of share links: GET /share/<token>, the one address of the wiki
// that shows a page of it to someone without an account. What a link shows
// is Pages.OpenShare's to say; the door asks the wiki nothing else, and the
// request is asked as nobody, so what a line here called by mistake would
// answer nothing (go/guards/share_guard_test.go holds this file to it).
//
// Every "no" is one answer, byte for byte. The log says a link's id at most,
// never the address, which is all it takes to open the link.

package web

import (
	"bytes"
	"context"
	"errors"
	"html/template"
	"net/http"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
)

const (
	// sharePath: what a share link's address starts with.
	sharePath = "/share/"
	// shareTokenMax: the longest token looked up; one of ours has 64 characters.
	shareTokenMax = 128
	// The pages worked out at once for whoever has a link, and by one link half
	// as many: a folder's start reads every page of it, and a page can be
	// written that takes seconds to render. One more waits shareWait for its
	// turn, then is asked to come again after shareRetry seconds.
	shareSlotsAll = 4
	shareWait     = 5 * time.Second
	shareRetry    = "10"
)

// shareCSP: the policy of all that answers at a share link's address: what
// pageCSP allows from Zonewiki itself, without external-content's hosts, and
// no form, so that neither a page's styles nor a diagram drawn from its text
// (Mermaid loads what its source names) tells another host who reads it.
const shareCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; media-src 'self' data:; frame-src 'self'; font-src 'self' data:; connect-src 'self'; " +
	"object-src 'none'; base-uri 'none'; form-action 'none'"

// shareRoutes: the share links' routes, there only while links are switched
// on: off, their addresses are unknown ones like any other.
func (sv *Server) shareRoutes(mux *http.ServeMux) {
	if !sv.wk.Store.Cfg.ShareLinks {
		return
	}
	mux.HandleFunc("GET /share/{token}", sv.byShare(sv.sharePage))
}

// shareExempt: r asks for a share link's address, which needs no login, while
// links are switched on.
func (sv *Server) shareExempt(r *http.Request) bool {
	return sv.wk.Store.Cfg.ShareLinks && strings.HasPrefix(r.URL.Path, sharePath) && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

// byShare: a route of a share link's, all of them: draw makes the whole answer
// for what the link in the address shows, whose links are written below
// base, and it is sent only if the link still holds then.
func (sv *Server) byShare(draw func(o *pages.OpenedShare, base string) ([]byte, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s := sv.wk.Store.Settings()
		r = withAsker(r, letIn(s, access.Nobody()), "")
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", shareCSP)
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		h.Set("Cache-Control", "no-store")
		answer, err := sv.shareAnswer(r, draw)
		switch {
		case errors.Is(err, access.ErrNoShare):
			w.WriteHeader(http.StatusNotFound)
			answer = sv.shareSays("This link doesn't work", "It may have expired or been ended, or what it showed isn't there any more. Ask whoever sent it for a new one.")
		case err != nil:
			h.Set("Retry-After", shareRetry)
			w.WriteHeader(http.StatusServiceUnavailable)
			answer = sv.shareSays("This link can't be opened just now", "Try again in a moment.")
		}
		_, _ = w.Write(answer)
	}
}

// shareAnswer: byShare's answer, or why there is none: access.ErrNoShare for
// every "no", any other error where no slot came free or it couldn't be told
// (then logged here, but for a caller who has gone). The slot is given back
// before a byte is sent, so a slow reader holds none.
func (sv *Server) shareAnswer(r *http.Request, draw func(o *pages.OpenedShare, base string) ([]byte, error)) ([]byte, error) {
	token := r.PathValue("token")
	if len(token) > shareTokenMax {
		return nil, access.ErrNoShare
	}
	wait, stop := context.WithTimeout(r.Context(), shareWait)
	defer stop()
	free, err := sv.shareSlots.Wait(wait, token)
	if err != nil {
		return nil, err
	}
	defer free()
	o, err := sv.wk.Pages.OpenShare(r.Context(), token, "", r.Host)
	if err != nil {
		if !errors.Is(err, access.ErrNoShare) && r.Context().Err() == nil {
			oplog.Logf("a share link can't be looked up: %v", err)
		}
		return nil, err
	}
	answer, err := draw(o, sharePath+token)
	if err != nil {
		oplog.Logf("share link %s can't be shown: %v", o.ID, err)
		return nil, err
	}
	if !o.Holds() {
		return nil, access.ErrNoShare
	}
	return answer, nil
}

// shareView: what share.html shows: a page (Article), or a few words (Said).
type shareView struct {
	Title, Tldr, Said     string
	Contents, Article     template.HTML
	Imprint, Privacy      string
	LightMedia, DarkMedia string // the device's, as no cookie is read (themeMedia)
}

// sharePage: the page a link shows; for a folder's its index, or words alone
// where it has none to show: the folder's list, and the links between its
// pages, aren't there yet, so another page of it is "(another page)" here.
func (sv *Server) sharePage(o *pages.OpenedShare, base string) ([]byte, error) {
	if o.Rel == "" {
		return sv.shareDrawn(shareView{Title: "Shared folder", Said: "This folder has no page to start with."})
	}
	article, contents := renderShared(mdtext.StripH1(o.Text), o.Sources, shareSite{
		Rel: o.Rel, Place: o.Place, Files: o.Files,
		Reaches:  func(rel string) bool { return rel == o.Rel },
		PageAddr: func(string) string { return base },
		Own:      mdtext.AddressesOf(o.Hosts),
	})
	return sv.shareDrawn(shareView{Title: o.Title, Tldr: o.Tldr, Contents: railToc(contents), Article: htmlOf(article)})
}

// shareSays: a page of a few words, for a link that shows nothing.
func (sv *Server) shareSays(title, said string) []byte {
	answer, err := sv.shareDrawn(shareView{Title: title, Said: said})
	if err != nil {
		oplog.Logf("rendering share.html: %v", err)
	}
	return answer
}

// shareDrawn: v in its frame, with who runs the wiki below it.
func (sv *Server) shareDrawn(v shareView) ([]byte, error) {
	s := sv.wk.Store.Settings()
	v.Imprint, v.Privacy = s.Imprint, s.Privacy
	v.LightMedia, v.DarkMedia = themeMedia("")
	var b bytes.Buffer
	if err := templates.ExecuteTemplate(&b, "share", v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
