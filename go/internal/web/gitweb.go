// The /git/ door (design-9): a space's history cloned with git over HTTP,
// git's smart protocol, upload-pack only, a token as Basic auth's password.
// Who clones which store is access's, which runs the store's clone only
// once it judged so (Access.Clone); the protocol's bytes are the store's
// (CloneRefs, ClonePack through it, CloneRefused). The door reads the
// token, the route and the answer, and writes nothing of the protocol.

package web

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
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

// The slots of packs being sent (design-9 section 6): at most
// gitSlotsAll at once in the whole wiki and gitSlotsEach by user; one
// asked for while they are taken waits gitSlotsRetry (Retry-After).
const (
	gitSlotsAll   = 2
	gitSlotsEach  = 1
	gitSlotsRetry = 30 * time.Second
)

// gitBodyWait: how long a pack's request's body may take in all, from
// when the door starts reading it; a read past it fails (readWithin). The slot is
// taken before the body is read, and a body sent a byte now and then
// (never standing still for stallTime) would hold it without end. Git
// sends its wants and haves at once, a few KiB, gzipped when long; a
// minute is plenty over a slow line. A var for the tests.
var gitBodyWait = 60 * time.Second

// gitSlots: the packs being sent now, in all and by user, counted in
// memory only: nothing of it is stored, a start begins with none.
type gitSlots struct {
	sync.Mutex
	all    int
	byUser map[string]int
}

// take: a slot for a pack of user's, and the function that gives it back;
// ok false: none free (no slot taken).
func (s *gitSlots) take(user string) (free func(), ok bool) {
	s.Lock()
	defer s.Unlock()
	if s.all >= gitSlotsAll || s.byUser[user] >= gitSlotsEach {
		return nil, false
	}
	if s.byUser == nil {
		s.byUser = map[string]int{}
	}
	s.all++
	s.byUser[user]++
	return func() {
		s.Lock()
		defer s.Unlock()
		s.all--
		if s.byUser[user]--; s.byUser[user] <= 0 {
			delete(s.byUser, user)
		}
	}, true
}

// gitDoor: GET and POST /git/{repo...}. In order: the token (401 without
// a right one, before anything is looked up, so a space that isn't there
// and a wrong token can't be told apart; wrong ones counted as at /mcp);
// the route (gitRoute); then the judge and the store's run in one call
// (Access.Clone), answered by its verdict and the run's end; a pack's
// request first has its body unpacked (gitBody) and takes a slot
// (gitSlots: 429 while none is free; an advertisement takes none), and has
// its token asked again once the body is read (Clone's again): one gone
// meanwhile gets the not-there twin.
// Whatever isn't a clone of a space the asker clones is the not-there
// twin (gitNotThere), byte for byte the same, a closed space's to who was
// in it too; one they do clone whose repository can't be served now is
// told so in git's words (gitEnded, gitRefused). No answer is kept; each
// pack and each failed run writes a log line (gitLogged), a refusal none.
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
	var body io.Reader // nil: the advertisement
	if pack {
		readWithin(r, gitBodyWait)
		if body, ok = gitBody(w, r); !ok {
			return
		}
		free, ok := sv.gitSlots.take(userOf(r).Name)
		if !ok {
			w.Header().Set("Retry-After", store.Itoa(int(gitSlotsRetry.Seconds())))
			http.Error(w, "Too Many Requests: other clones are being sent", http.StatusTooManyRequests)
			return
		}
		defer free()
	}
	out := newGitFlusher(w, pack)
	start := sv.wk.Store.Now()
	again := func() (asker.Asker, bool) { user, _, _, ok := sv.tokenAsker(gitToken(r)); return user, ok }
	ans, n, err := sv.wk.Access.Clone(r.Context(), userOf(r), key, body, again, out)
	switch ans.Verdict {
	case access.Clones:
		if (pack || err != nil) && !errors.Is(err, errGitBodyBroken) {
			gitLogged(r, key, n, sv.wk.Store.Now().Sub(start), err)
		}
		gitEnded(w, out, n, err)
	default:
		gitNotThere(w)
	}
}

// gitBody: the body of r, a pack's request, as git sent it: as it came,
// or gzip unpacked (git gzips a long list of haves) and read at most
// bodyMax unpacked (past it the read fails as one past the body limit
// does: 413, gitEnded). A read the connection fails is errGitBodyGone, a
// gzip stream broken past its header errGitBodyBroken (gitRead). Another
// encoding is 415, a gzip header that isn't one 400, before any lookup,
// the same for every path. ok false: answered.
func gitBody(w http.ResponseWriter, r *http.Request) (io.Reader, bool) {
	sent := gitRead{r.Body, errGitBodyGone}
	switch r.Header.Get("Content-Encoding") {
	case "":
		return sent, true
	case "gzip":
		z, err := gzip.NewReader(sent)
		if err != nil {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return nil, false
		}
		return http.MaxBytesReader(w, io.NopCloser(gitRead{z, errGitBodyBroken}), bodyMax), true
	}
	http.Error(w, "Unsupported Media Type", http.StatusUnsupportedMediaType)
	return nil, false
}

// The errors of a pack's request's body read (gitRead): the connection
// failed (the client gone, stalled or past gitBodyWait), or the gzip
// stream is broken past its header.
var (
	errGitBodyGone   = errors.New("the request's body didn't come whole: the client stopped, was slow or is gone")
	errGitBodyBroken = errors.New("the request's body is broken gzip")
)

// gitRead: a body's reader whose errors are as, but the end (io.EOF),
// one past a body limit (413) and errGitBodyGone, passed on as they are.
// The net's own error names the client's address, and goes to the log.
type gitRead struct {
	io.Reader
	as error
}

func (g gitRead) Read(p []byte) (int, error) {
	n, err := g.Reader.Read(p)
	if err != nil && err != io.EOF && !tooLarge(err) && !errors.Is(err, errGitBodyGone) {
		err = g.as
	}
	return n, err
}

// gitLogged: the log's line of a pack, or of a run that failed: who (the
// asker's user, the connection's name when one), which store, the bytes
// written, the seconds, and how it ended (err nil: done; else the
// error, git's stderr in it bounded by the store). Never the token, a
// header or what the request said (the store's errors quote none of it).
func gitLogged(r *http.Request, key storage.StoreKey, n int64, took time.Duration, err error) {
	who := fmt.Sprintf("%q", userOf(r).Name)
	if via := viaOf(r); via != "" {
		who += fmt.Sprintf(" via %q", via)
	}
	ended := "done"
	if err != nil {
		ended = "ended: " + err.Error()
	}
	oplog.Logf("clone of %q by %s: %d bytes in %.1fs, %s", key, who, n, took.Seconds(), ended)
}

// gitEnded answers what the store's run ended in (Access.Clone), n
// bytes written to out. Once anything went out, the answer is under
// way: it ends where it stopped (the client reports an early end), and
// a refusal after it would only be garbage in the pack. Before that, a
// store that has no such repository is the not-there twin; a pack's
// request past bodyMax (as sent or unpacked) is 413; one asking what
// isn't served is told so; broken gzip is 400; any other failure (a
// repository that can't be served, a body that didn't come whole, git
// failing or giving nothing)
// refuses in git's words, the cause in the log (gitLogged).
func gitEnded(w http.ResponseWriter, out *gitFlusher, n int64, err error) {
	switch {
	case err == nil, out.wrote:
	case errors.Is(err, store.ErrCloneNotThere):
		gitNotThere(w)
	case tooLarge(err):
		tooLargeError(w, bodyMax) // the wants and haves, past bodyMax
	case errors.Is(err, store.ErrCloneNotServed):
		gitRefused(w, out.pack, store.MsgCloneNotServed.With().String())
	case errors.Is(err, errGitBodyBroken):
		http.Error(w, "Bad Request", http.StatusBadRequest) // as a broken gzip header (gitBody)
	default:
		gitRefused(w, out.pack, store.MsgCloneNotNow.With().String())
	}
}

// gitToken: the token r carries, as Basic auth's password (git asks for a
// user name too, which isn't read) or as a bearer token; "" none.
func gitToken(r *http.Request) string {
	if _, password, basic := r.BasicAuth(); basic {
		return password
	}
	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(bearer)
}

// gitAsker: r as the asker the token it carries (gitToken) gives
// (tokenAsker). No Authorization: 401, not counted (a client
// finding out how to sign in); a wrong token: the same 401, counted on
// mcpThrottle by client as at /mcp, and 429 while the client waits. A
// session cookie is never read here. ok false: answered.
func (sv *Server) gitAsker(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	if r.Header.Get("Authorization") == "" {
		gitUnauthorized(w)
		return r, false
	}
	user, via := asker.Asker{}, ""
	ok, wait := sv.mcpThrottle.Try(sv.wk.Store, sv.clientKey(r), "", func() (ok bool) { // a token names no account
		user, via, _, ok = sv.tokenAsker(gitToken(r))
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

// gitRefused: a clone refused with why, to one who is in the space, as
// the answer git reads at that request and prints as "remote error:
// <why>": the advertisement's (store.CloneRefused), or a pack's (pack:
// store.ClonePackRefused, where the advertisement's would be a protocol
// error and the words lost).
func gitRefused(w http.ResponseWriter, pack bool, why string) {
	if pack {
		w.Header().Set("Content-Type", gitPackType)
		_ = store.ClonePackRefused(w, why) // a client gone: nothing more to say
		return
	}
	w.Header().Set("Content-Type", gitRefsType)
	_ = store.CloneRefused(w, why)
}

// gitFlusher: the response, flushed after every write, so git's
// keepalives and each part of a pack reach the client as they come (a
// proxy or the server's buffer holding them back would trip the client's
// and noStalls' timeouts). wrote: a write was tried, so the status and
// maybe part of the answer have gone out. pack: the answer is a pack's,
// not the advertisement; its Content-Type is set on the first write, so
// an answer that isn't git's keeps its own.
type gitFlusher struct {
	w     http.ResponseWriter
	rc    *http.ResponseController
	pack  bool
	wrote bool
}

func newGitFlusher(w http.ResponseWriter, pack bool) *gitFlusher {
	return &gitFlusher{w: w, rc: http.NewResponseController(w), pack: pack}
}

func (f *gitFlusher) Write(p []byte) (int, error) {
	if !f.wrote {
		kind := gitRefsType
		if f.pack {
			kind = gitPackType
		}
		f.w.Header().Set("Content-Type", kind)
	}
	f.wrote = true
	n, err := f.w.Write(p)
	if err == nil {
		err = f.rc.Flush()
	}
	return n, err
}
