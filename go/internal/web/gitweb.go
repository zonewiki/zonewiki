// The /git/ door (design-9): a space's history cloned with git over HTTP,
// git's smart protocol, upload-pack only, a token as Basic auth's password.
// Who clones which store is access's ClonesStore; the protocol's bytes
// are the store's (CloneRefs, ClonePack, CloneRefused). The door reads the
// token, the route and the answer, and writes nothing of the protocol.

package web

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// The two requests of a clone or fetch over git's smart HTTP protocol:
// GET <key>/info/refs?service=git-upload-pack, then POST
// <key>/git-upload-pack with the wants and haves; each spelled exactly so.
const (
	gitRefsSuffix  = "/info/refs"
	gitRefsQuery   = "service=git-upload-pack"
	gitPackSuffix  = "/git-upload-pack"
	gitPackRequest = "application/x-git-upload-pack-request"
	gitRefsType    = "application/x-git-upload-pack-advertisement"
	gitPackType    = "application/x-git-upload-pack-result"
)

// gitDoor: GET and POST /git/{repo...}. In order: the token (401 without
// a right one, before anything is looked up, so a space that isn't there
// and a wrong token can't be told apart; wrong ones counted as at /mcp);
// the route (gitRoute); the judge (ClonesStore); then the store's answer.
// Whatever isn't a clone of a space the asker clones is the not-there
// twin (gitNotThere), byte for byte the same; a space they are in that is
// closed is told why in git's words (gitRefused). No answer is kept.
func (sv *Server) gitDoor(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r, ok := sv.gitAsker(w, r)
	if !ok {
		return
	}
	key, pack, ok := gitRoute(r)
	if !ok || sharingOn(r) {
		// A browser in sharing mode shows nothing it isn't asked to:
		// the cookie only ever refuses here, never lets in.
		gitNotThere(w)
		return
	}
	ans := sv.wk.Access.ClonesStore(userOf(r), key)
	switch ans.Verdict {
	case access.Clones:
	case access.CloneClosed:
		gitRefused(w, string(ans.Why)) // the judge's words, a catalog key without values
		return
	default:
		gitNotThere(w)
		return
	}
	if pack {
		sv.gitPack(w, r, key)
		return
	}
	w.Header().Set("Content-Type", gitRefsType)
	out := newGitFlusher(w)
	n, err := sv.wk.Store.CloneRefs(r.Context(), key, out)
	gitEnded(w, out, key, n, err)
}

// gitPack: the pack for the wants and haves in r's body (at most bodyMax:
// 413 past it), streamed as git writes it.
func (sv *Server) gitPack(w http.ResponseWriter, r *http.Request, key storage.StoreKey) {
	if r.Header.Get("Content-Encoding") != "" {
		// Git gzips a long list of haves; until the door unpacks it
		// (design-9 section 3), it is refused rather than handed to git
		// as it came.
		http.Error(w, "Unsupported Media Type", http.StatusUnsupportedMediaType)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		if tooLarge(err) {
			tooLargeError(w, bodyMax)
		} else {
			http.Error(w, "Bad Request", http.StatusBadRequest)
		}
		return
	}
	w.Header().Set("Content-Type", gitPackType)
	out := newGitFlusher(w)
	n, err := sv.wk.Store.ClonePack(r.Context(), key, string(body), out)
	gitEnded(w, out, key, n, err)
}

// gitEnded answers what the store's run ended in, n bytes written to out.
// Once anything went out, the answer is under way: it ends where it
// stopped (the client reports an early end), and a refusal after it would
// only be garbage in the pack. Before that, a store that has no such
// repository is the not-there twin, and any other failure (a repository
// that can't be served, git failing or giving nothing) refuses in git's
// words, the cause in the log.
func gitEnded(w http.ResponseWriter, out *gitFlusher, key storage.StoreKey, n int64, err error) {
	switch {
	case err == nil:
	case out.wrote:
		oplog.Logf("clone of %q ended after %d bytes: %v", key, n, err)
	case errors.Is(err, store.ErrCloneNotThere):
		gitNotThere(w)
	default:
		oplog.Logf("clone of %q refused: %v", key, err)
		gitRefused(w, store.MsgCloneNotNow.With().String())
	}
}

// gitAsker: r as the asker the token it carries gives (tokenAsker), as
// Basic auth's password (git asks for a user name too, which isn't read)
// or as a bearer token. No Authorization: 401, not counted (a client
// finding out how to sign in); a wrong token: the same 401, counted on
// mcpThrottle by client as at /mcp, and 429 while the client waits. A
// session cookie is never read here. ok false: answered.
func (sv *Server) gitAsker(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	auth := r.Header.Get("Authorization")
	if auth == "" {
		gitUnauthorized(w)
		return r, false
	}
	given := ""
	if _, password, basic := r.BasicAuth(); basic {
		given = password
	} else if bearer, ok := strings.CutPrefix(auth, "Bearer "); ok {
		given = strings.TrimSpace(bearer)
	}
	user, via := asker.Asker{}, ""
	ok, wait := sv.mcpThrottle.Try(sv.wk.Store, sv.clientKey(r), "", func() (ok bool) { // a token names no account
		user, via, _, ok = sv.tokenAsker(given)
		return ok
	})
	if wait > 0 {
		w.Header().Set("Retry-After", store.Itoa(int(wait.Seconds())+1))
		http.Error(w, waitMessage(wait), http.StatusTooManyRequests)
		return r, false
	}
	if !ok {
		gitUnauthorized(w)
		return r, false
	}
	return withAsker(r, user, via), true
}

// gitRoute: the store key r asks to clone, as spelled after /git/, and
// whether it asks for the pack (POST) or the advertisement (GET). ok
// false for anything but the two requests spelled exactly: the dumb
// protocol's info/refs (no service), receive-pack, HEAD, a file of the
// repository, another content type, and a path escaped past its plain
// spelling (%2F, %7E), which is no store's key.
func gitRoute(r *http.Request) (key storage.StoreKey, pack, ok bool) {
	if r.URL.RawPath != "" {
		return "", false, false
	}
	rest, k := r.PathValue("repo"), ""
	switch r.Method {
	case http.MethodGet:
		k, ok = strings.CutSuffix(rest, gitRefsSuffix)
		ok = ok && r.URL.RawQuery == gitRefsQuery
	case http.MethodPost:
		k, ok = strings.CutSuffix(rest, gitPackSuffix)
		ok, pack = ok && r.Header.Get("Content-Type") == gitPackRequest, true
	}
	if !ok || k == "" {
		return "", false, false
	}
	return storage.StoreKey(k), pack, true
}

// gitUnauthorized: the one 401 of /git/, for no token and a wrong one
// alike, whatever the path.
func gitUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="Zonewiki"`)
	http.Error(w, "Unauthorized", http.StatusUnauthorized)
}

// gitNotThere: the one answer of /git/ for a space that isn't there, or
// isn't the asker's, and for every request that isn't a clone's.
func gitNotThere(w http.ResponseWriter) {
	http.Error(w, "Not Found", http.StatusNotFound)
}

// gitRefused: a clone refused with why, to one who is in the space: the
// advertisement git prints as "remote error: <why>" (store.CloneRefused).
func gitRefused(w http.ResponseWriter, why string) {
	w.Header().Set("Content-Type", gitRefsType)
	_ = store.CloneRefused(w, why) // a client gone: nothing more to say
}

// gitFlusher: the response, flushed after every write, so git's
// keepalives and each part of a pack reach the client as they come (a
// proxy or the server's buffer holding them back would trip the client's
// and noStalls' timeouts). wrote: a write was tried, so the status and
// maybe part of the answer have gone out.
type gitFlusher struct {
	w     http.ResponseWriter
	rc    *http.ResponseController
	wrote bool
}

func newGitFlusher(w http.ResponseWriter) *gitFlusher {
	return &gitFlusher{w: w, rc: http.NewResponseController(w)}
}

func (f *gitFlusher) Write(p []byte) (int, error) {
	f.wrote = true
	n, err := f.w.Write(p)
	if err == nil {
		err = f.rc.Flush()
	}
	return n, err
}
