// The door of share links: GET /share/<token>, the one address of the wiki
// that shows a page of it, or a folder's start, to someone without an account,
// and below it /page/<name>, a page of the folder, named from the folder on,
// and /file/<name>, a file that such a page shows. What a link shows
// is Pages.OpenShare's to say; the door asks the wiki nothing else, and the
// request is asked as nobody, so what a line here called by mistake would
// answer nothing (go/guards/share_guard_test.go holds this file to it).
//
// Every "no" is one answer, byte for byte. The log says a link's id at most,
// never the address, which is all it takes to open the link.

package web

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/slots"
)

const (
	// sharePath: what a share link's address starts with.
	sharePath = "/share/"
	// shareTokenMax: the longest token looked up; one of ours has 64 characters.
	shareTokenMax = 128
	// The pages worked out at once for whoever has a link, and by one link half
	// as many: a folder's start reads every page of it, and a page can be
	// written that takes seconds to render. One more waits shareWait for its
	// turn, then is asked to come again after shareRetry seconds. A file waits
	// shareFileWait: a browser asks for all of a page's pictures at once and
	// for none of them again, and each renders the page once more. Files have
	// as many turns of their own, so that no page waits behind them: at most
	// twice shareSlotsAll renders run at once, of one link shareSlotsAll.
	shareSlotsAll = 4
	shareWait     = 5 * time.Second
	shareFileWait = 30 * time.Second
	shareRetry    = "10"
	// The most that wait for a page and for a file, in all and of one link,
	// and one more is refused at once: each holds one of the connections the
	// wiki serves (limitListener), members' too. For files it is enough for a
	// page with many pictures behind a proxy that asks for all at once.
	sharePagesWait, shareLinkPagesWait = 15, 10
	shareFilesWait, shareLinkFilesWait = 60, 50
)

// shareTurns: the turns of the pages and of the files share links show, none
// taken.
func shareTurns() (pages, files *slots.Slots) {
	return slots.NewQueued(shareSlotsAll, shareLinkPagesWait, sharePagesWait), slots.NewQueued(shareSlotsAll, shareLinkFilesWait, shareFilesWait)
}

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
	mux.HandleFunc("GET /share/{token}/page/{rest...}", sv.byShare(sv.sharePage))
	mux.HandleFunc("GET /share/{token}/file/{name}", sv.byShare(sv.shareFile))
}

// shareExempt: r asks for a share link's address, which needs no login, while
// links are switched on.
func (sv *Server) shareExempt(r *http.Request) bool {
	return sv.wk.Store.Cfg.ShareLinks && strings.HasPrefix(r.URL.Path, sharePath) && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

// shareAsked: what a share link's address asks for besides its page: Base,
// the link's own address, below which its page's links are written (it holds
// the token: never logged), Rest, the page of a folder, named from the folder
// on ("" the link's start), and the name of a File, "" for the page itself.
type shareAsked struct{ Base, Rest, File string }

// shareAnswer: what is sent for it: a page, or an open file.
type shareAnswer struct {
	body []byte  // the page's, whole
	file fs.File // nil: the page
}

// shareDraw makes the whole answer for what a link shows and its address
// asks for. An error is access.ErrNoShare for a "no".
type shareDraw func(o *pages.OpenedShare, asked shareAsked) (shareAnswer, error)

// shareStored: an answer of a share link's, which nothing keeps: no-store is
// said again as it starts, since http.ServeContent takes it from its own
// errors (a range the file doesn't have).
type shareStored struct{ http.ResponseWriter }

func (w shareStored) WriteHeader(status int) {
	w.Header().Set("Cache-Control", "no-store")
	w.ResponseWriter.WriteHeader(status)
}

func (w shareStored) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// byShare: a route of a share link's, all of them: draw makes the answer, and
// it is sent only if the link, and what the answer shows, still hold then.
func (sv *Server) byShare(draw shareDraw) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, w := sv.wk.Store.Settings(), shareStored{w}
		r = withAsker(r, letIn(s, access.Nobody()), "")
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", shareCSP)
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		h.Set("Cache-Control", "no-store")
		answer, err := sv.shareMade(r, draw)
		switch {
		case errors.Is(err, access.ErrNoShare):
			w.WriteHeader(http.StatusNotFound)
			answer.body = sv.shareSays("This link doesn't work", "It may have expired or been ended, or what it showed isn't there any more. Ask whoever sent it for a new one.")
		case err != nil:
			h.Set("Retry-After", shareRetry)
			w.WriteHeader(http.StatusServiceUnavailable)
			answer.body = sv.shareSays("This link can't be opened just now", "Try again in a moment.")
		case answer.file != nil:
			shareFileSent(w, r, answer.file)
			return
		}
		_, _ = w.Write(answer.body)
	}
}

// shareMade: byShare's answer, or why there is none: access.ErrNoShare for
// every "no", any other error where no slot came free, too many wait for one
// or it couldn't be told
// (then logged here, but for a caller who has gone). The slot is given back
// before a byte is sent, so a slow reader holds none, of a big file either.
func (sv *Server) shareMade(r *http.Request, draw shareDraw) (shareAnswer, error) {
	token, turns, turn := r.PathValue("token"), sv.shareSlots, shareWait
	asked := shareAsked{Base: sharePath + token, Rest: r.PathValue("rest"), File: r.PathValue("name")}
	if len(token) > shareTokenMax || asked.Rest == "" && strings.HasSuffix(r.Pattern, "/page/{rest...}") { // /page/ is no page, nor the start
		return shareAnswer{}, access.ErrNoShare
	}
	if asked.File != "" {
		asked.Rest = r.URL.Query().Get("on") // the page that shows it (shareFileAddr)
		turns, turn = sv.shareFileSlots, shareFileWait
	}
	wait, stop := context.WithTimeout(r.Context(), turn)
	defer stop()
	free, err := turns.Wait(wait, token)
	if err != nil {
		return shareAnswer{}, err
	}
	defer free()
	o, err := sv.wk.Pages.OpenShare(r.Context(), token, asked.Rest, r.Host)
	if err != nil {
		if !errors.Is(err, access.ErrNoShare) && r.Context().Err() == nil {
			oplog.Logf("a share link can't be looked up: %v", err)
		}
		return shareAnswer{}, err
	}
	answer, err := draw(o, asked)
	if err != nil {
		if !errors.Is(err, access.ErrNoShare) {
			oplog.Logf("share link %s can't be shown: %v", o.ID, err)
		}
		return shareAnswer{}, err
	}
	gone := r.Context().Err()
	if gone == nil && o.Holds() { // no look at the pages for a caller who has gone
		return answer, nil
	}
	if answer.file != nil {
		_ = answer.file.Close()
	}
	if gone != nil {
		return shareAnswer{}, gone
	}
	return shareAnswer{}, access.ErrNoShare
}

// shareFile: a file the page shows, opened: one whose address the page's own
// render has, now and once it is about to be sent.
func (sv *Server) shareFile(o *pages.OpenedShare, asked shareAsked) (shareAnswer, error) {
	f, err := o.OpenFile(asked.File, func(text string, sources []string, files map[string]place.Place) bool {
		_, _, shown := shareRendered(o, asked.Base, text, sources, files)
		return shown[asked.File]
	})
	return shareAnswer{file: f}, err
}

// sharePageAddr: the address below base of the page at rest, "" a page's own
// link. A folder's index opens at the link's start, with the list.
func sharePageAddr(base, rest string) string {
	if rest == "" || rest == shareIndex {
		return base
	}
	return base + mdtext.PathURL("page", rest)
}

// shareIndex: the rest of the page a folder's link starts with.
const shareIndex = "index"

// shareFileAddr: the address below base of the file name that the page at
// rest shows.
func shareFileAddr(base, rest, name string) string {
	addr := base + mdtext.PathURL("file", name)
	if rest != "" {
		addr += "?on=" + url.QueryEscape(rest)
	}
	return addr
}

// shareFileSalt: in the ETag of each file sent, new with every start. Without
// it, who has the link and the file could try times until one gives the ETag,
// and so learn when the file was put there.
var shareFileSalt = rand.Text()

// shareFileSent sends f, a page's file, and closes it, with the type an upload
// has at its own address (uploadHead) and nothing of when it was put there.
// What has no policy of its own keeps the share's: the wiki's page's would
// name the hosts of external-content. The Referer is left out, as it is what
// lets an HTML file run its scripts in the wiki's own view (htmlPolicy).
func shareFileSent(w http.ResponseWriter, r *http.Request, f fs.File) {
	r = r.Clone(r.Context())
	r.Header.Del("Referer")
	name := r.PathValue("name")
	serveOpened(w, r, f, name, uploadHead(w.Header(), r, name), shareFileSalt+r.URL.Path)
}

// shareView: what share.html shows: a page (Article), a folder's Pages, below
// its first page or alone, or a few words (Said).
type shareView struct {
	Title, Tldr, Said     string
	Contents, Article     template.HTML
	Back                  string // the address of the folder's start, on its other pages
	Pages                 []shareListed
	Imprint, Privacy      string
	LightMedia, DarkMedia string // the device's, as no cookie is read (themeMedia)
}

// shareListed: a page in a folder's list: its title, its address, and the
// folder it is in below the shared one ("sub/", "" for none), which tells two
// of one title apart.
type shareListed struct{ Title, Addr, In string }

// sharePage: the page a link shows, a folder's list at its start, below its
// index where that is in reach, else under words that name no folder.
func (sv *Server) sharePage(o *pages.OpenedShare, asked shareAsked) (shareAnswer, error) {
	v := shareView{Title: "Shared folder", Pages: shareList(o, asked.Base)}
	if o.Rel != "" {
		article, contents, _ := shareRendered(o, asked.Base, o.Text, o.Sources, o.Files)
		v.Title, v.Tldr, v.Contents, v.Article = o.Title, o.Tldr, railToc(contents), htmlOf(article)
	}
	if o.Folder && asked.Rest != "" {
		v.Back = asked.Base
	}
	body, err := sv.shareDrawn(v)
	return shareAnswer{body: body}, err
}

// shareList: o's Entries by title, without the page shown.
func shareList(o *pages.OpenedShare, base string) (list []shareListed) {
	for _, e := range o.Entries {
		if o.Rel != "" && e.Rest == shareIndex {
			continue
		}
		in, name := path.Split(e.Rest)
		list = append(list, shareListed{Title: cmp.Or(e.Title, name), Addr: sharePageAddr(base, e.Rest), In: in})
	}
	slices.SortStableFunc(list, func(a, b shareListed) int { return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)) })
	return list
}

// shareRendered: renderShared of o's page as it is below base, text, sources
// and files being o's own or what they have become since. The page's route and
// its files' both ask here, so that no file is served that the page as it is
// drawn doesn't show. A link to another page of the folder opens it below
// base, each asked of o, so that Holds asks for it again.
func shareRendered(o *pages.OpenedShare, base, text string, sources []string, files map[string]place.Place) (string, []render.TOCEntry, map[string]bool) {
	rest, _ := o.RestOf(o.Rel)
	return renderShared(mdtext.StripH1(text), sources, shareSite{
		Rel: o.Rel, Place: o.Place, Files: files,
		Reaches:  o.Reaches,
		PageAddr: func(rel string) string { rest, _ := o.RestOf(rel); return sharePageAddr(base, rest) },
		FileAddr: func(name string) string { return shareFileAddr(base, rest, name) },
		Own:      mdtext.AddressesOf(o.Hosts),
	})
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
