// What a page that moves to another space takes along of the uploads it
// shows (docs/spec/users.md, Private uploads): copies of the files of the
// space it leaves, worked out first without holding any file's bytes
// (planUploads), landed with the move as writes streamed from their
// files (shared.FileBody, MoveWithLinks); the moved page's links at the
// copies (takenText).
// Every form of link the wiki serves as an upload is found (UploadRefs).

package pages

import (
	"context"
	"errors"
	"fmt"
	"html"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// uploadPlan: what the pages of a move take along of the uploads they show
// (planUploads): the copies to make, each once, for each page moved (its
// old slug) the name in its new space's uploads of each file it takes
// (takenText), and the host of the wiki's own address (base-url; "" for
// none), with which a link is the wiki's own too.
type UploadPlan struct {
	Copies []uploadCopy
	names  map[string]map[string]string
	host   string
	layout place.StoreLayout // the wiki's, the pages' rels read under it
	// there: SpacedUploadLinks's exists for a page moving where it takes
	// no copies (uploadLooks.there), whose relative links TakenText still
	// writes as the file's address
	there func(slug string, from place.Place) uploadsThere
}

// uploadCopy: one upload a move takes along: the page that takes it first
// (for what a failure says), the file it is copied from (its rel) and its
// size, the file the copy goes to (its rel), and whether that file holds
// the same bytes already (it was there), with its stamp then (at), which
// the move's landing expects: a copy not there expects nothing there.
type uploadCopy struct {
	page, Src, Rel string
	to             place.Place // the place the copy goes into
	size           int64
	There          bool
	at             storage.Stamp
}

// copyKey: a file taken along into one space, which a move copies once
// however many of its pages, and links, show it.
type copyKey struct {
	src string
	to  place.Place
}

// takesUploads: a page moving from one place to another takes the uploads
// it shows along: two places of different people (not two private spaces
// of one user, whose files their user alone sees wherever they stay: Place.SamePeople),
// both keeping uploads (no one's keeps none: its files stay, seen by no
// more people than before).
func takesUploads(l place.StoreLayout, from, to place.Place) bool {
	_, fromKeeps := l.Uploads(from)
	_, toKeeps := l.Uploads(to)
	return !from.SamePeople(to) && fromKeeps && toKeeps
}

// uploadsRefused: why the pages moved (a slug and its new one) can't take
// the uploads they show along (planUploads), nil when they can. Asked by
// the moves' checks beside MovePullsRefused (a space's end asks it with its links, moveAskPlain), so that
// such a move is refused before its question is asked, and again by the
// move's write (moveWithLinks) before anything is written, for every door.
func (pg *Pages) uploadsRefused(moved map[string]string) error {
	_, err := pg.PlanUploads(moved)
	return err
}

// MoveAsk: what user's moves (old → new slug) ask before they are made
// (shared.MoveQuestion; nil within one space), with the files they copy
// into the spaces their pages enter (PlanUploads), so that a file
// uploaded between the question and the yes is shown, and its yes is
// another. err: the copies can't be planned (uploadsRefused), or user
// doesn't see a space it names, either of which refuses the move too.
func (pg *Pages) MoveAsk(user access.Asker, moves map[string]string) (*shared.AskError, error) {
	plan, err := pg.PlanUploads(moves)
	if err != nil {
		return nil, err
	}
	return pg.MoveQuestion(user, moves, plan.copied(), nil)
}

// moveAsk: MoveAsk of user's moves, with the links the moving pages' texts
// make plain (movedPlain), which the question lists and its yes is to
// (shared.MoveQuestion's plain): the question checkReaders puts, which
// MoveWithLinks puts again of its own reads.
func (pg *Pages) moveAsk(user access.Asker, moves map[string]string) (*shared.AskError, error) {
	ask, _, err := pg.moveAskPlain(user, moves)
	return ask, err
}

// moveAskPlain: moveAsk's question of user's moves (its yes is the one
// MoveWithLinks takes) and the links it makes plain, by the moving page's
// slug, each as written, in the order of its text. err: the copies can't be planned, a page can't be read, or user doesn't see
// a space it names.
func (pg *Pages) moveAskPlain(user access.Asker, moves map[string]string) (*shared.AskError, map[string][]string, error) {
	plan, err := pg.PlanUploads(moves)
	if err != nil {
		return nil, nil, err
	}
	plain, err := pg.movedPlain(user, moves)
	if err != nil {
		return nil, nil, err
	}
	ask, err := pg.MoveQuestion(user, moves, plan.copied(), plain)
	return ask, plain, err
}

// movedPlain: the links each moving page's text makes plain where the
// move rebases it (movedText: where its new place follows, linksInto),
// by its slug; a page that can't be read is the error (as movedFiles),
// one not there makes none.
func (pg *Pages) movedPlain(user access.Asker, moves map[string]string) (map[string][]string, error) {
	into, out := pg.linksInto(user, moves), map[string][]string{}
	for _, slug := range slices.Sorted(maps.Keys(moves)) {
		if !into(pg.PlaceOf(moves[slug])) {
			continue
		}
		text, err := pg.ReadPage(context.Background(), slug)
		if errors.Is(err, storage.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		if _, plain := pg.rebaseLinks(pg.SettingsUnder(user), text, slug, moves[slug], moves); len(plain) > 0 {
			out[slug] = plain
		}
	}
	return out, nil
}

// copied: the files the plan's copies write, by the place each goes to,
// each copy's rel to the rel of the file it is copied from; none that is
// there already with the same bytes, which shows no one anything new
// (MoveAsk).
func (plan UploadPlan) copied() map[place.Place]map[string]string {
	copied := map[place.Place]map[string]string{}
	for _, c := range plan.Copies {
		if c.There {
			continue
		}
		if copied[c.to] == nil {
			copied[c.to] = map[string]string{}
		}
		copied[c.to][c.Rel] = c.Src
	}
	return copied
}

// checkReaders: the moves (old → new slug) as far as they take pages to
// another space (docs/spec/users.md, Who may move a page to another space):
// a move inside one space asks nothing; one between two is made only once
// the door has put the question (MoveAsk) and been told yes to it:
// yes, the digest of the question it put (AskError.Digest), "" for none.
// A question that is no longer the one asked (a member list changed, a
// role on it, a page put into the folder since, a file uploaded since that
// the move would copy) is asked again, even where its words stay the same,
// so a yes moves nothing it wasn't asked.
// Who may make it the door's own checks ask before, of both ends: whoever
// writes in the space the page leaves and in the one it enters (CanWrite of
// the old slug and of the new), with no further rule for a move to fewer
// people, an admin's too. So the question names nothing the asker doesn't
// see. One rule for a rename, a folder's move, Move to space…, a note's Move to wiki
// and an assistant's rename_page and file_note.
func (pg *Pages) checkReaders(user access.Asker, moves map[string]string, yes string) error {
	ask, err := pg.moveAsk(user, moves)
	if err != nil {
		return err
	}
	if ask != nil && yes != ask.Digest() {
		return ask
	}
	return nil
}

// ownHost: the host of the wiki's address as its users' browsers know it
// (base-url), lower case; "" when it isn't set.
func (pg *Pages) ownHost() string {
	u, err := url.Parse(pg.Settings().BaseURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// planUploads: what the pages moved (a slug and its new one) take along of
// the uploads they show, outside code (uploadRefs): each file kept in the
// space a page leaves (a user's, a made space's, the main space's _assets/;
// from a private space, any of its user's: uploadLinks) is copied into the uploads of the space it enters, once for the whole
// move, a name taken there by a different file getting a number (-2, -3
// …). Nothing for a move within one space or from or into no one's
// (takesUploads); a link to a file of any other space, or to a name no
// file of the space has, stays as it is. No file's bytes are held: a file
// there under the same name and size is compared a piece at a time. err
// refuses the move: what is in the way where a copy goes, or a file of the
// space it leaves that can't be opened (uploadCopyOf), named in a space
// whoever moves the page writes in.
func (pg *Pages) PlanUploads(moved map[string]string) (UploadPlan, error) {
	plan := UploadPlan{names: map[string]map[string]string{}, host: pg.ownHost(), layout: pg.Layout()}
	looks := uploadLooks{pg, map[place.Place]map[string]*uploadLook{}, map[place.Place]uploadNames{}}
	plan.there = func(slug string, from place.Place) uploadsThere {
		return looks.there(slug, from, plan.host)
	}
	chosen, claimed := map[copyKey]string{}, map[string]bool{}
	for _, slug := range slices.Sorted(maps.Keys(moved)) {
		from, to := pg.PlaceOf(slug), pg.PlaceOf(moved[slug])
		if !takesUploads(plan.layout, from, to) {
			continue
		}
		text, err := pg.ReadPage(context.Background(), slug)
		if errors.Is(err, storage.ErrNotExist) {
			continue // no page to move: nothing of it to carry
		} else if err != nil {
			return UploadPlan{}, err // its links unknown: copies it may need not made
		}
		for _, u := range pg.uploadLinks(text, slug, from, plan.host, plan.there(slug, from)) {
			src, err := looks.source(slug, u)
			if err != nil {
				return UploadPlan{}, err
			} else if src == nil {
				continue // no upload of the space's: a name no file has
			}
			key := copyKey{src.Rel, to}
			name, done := chosen[key]
			if !done {
				c, err := pg.uploadCopyOf(slug, to, u.file, *src, claimed)
				if err != nil {
					return UploadPlan{}, err
				}
				name, chosen[key], claimed[c.Rel] = path.Base(c.Rel), path.Base(c.Rel), true
				plan.Copies = append(plan.Copies, c)
			}
			if plan.names[slug] == nil {
				plan.names[slug] = map[string]string{}
			}
			plan.names[slug][u.folder+"/"+u.file] = name
		}
	}
	return plan, nil
}

// uploadLooks: a plan's looks at the store for uploads by name
// (PlanUploads), each name of a place looked up once and its answer, a
// failure too, kept for the whole plan: every walk of a page's text asks
// for the same names, a long text for each many times, while no page can
// be written; and the names of a place's files, listed once, so that only
// a longer name one of them begins as is asked for (names).
type uploadLooks struct {
	pg     *Pages
	seen   map[place.Place]map[string]*uploadLook
	listed map[place.Place]uploadNames
}

// uploadLook: what the store has at an upload's rel (Files.Stat): the
// file, or why it couldn't be looked at.
type uploadLook struct {
	rel  string
	file storage.FileInfo
	err  error
}

// at: the look at the file name of p's uploads; nil where no file of p's
// has that name: UploadPath refuses it, it isn't there, or it is longer
// than the file system lets a file's name be (SQLite's store has no limit).
func (l uploadLooks) at(p place.Place, name string) *uploadLook {
	look, seen := l.seen[p][name]
	if seen {
		return look
	}
	if rel, ok := l.pg.UploadPath(p, name); ok {
		file, err := l.pg.FileStore().Stat(context.Background(), rel)
		if !errors.Is(err, storage.ErrNotExist) && !errors.Is(err, syscall.ENAMETOOLONG) {
			look = &uploadLook{rel, file, err}
		}
	}
	if l.seen[p] == nil {
		l.seen[p] = map[string]*uploadLook{}
	}
	l.seen[p][name] = look
	return look
}

// source: the file of the space's uploads the link u of the page slug
// names, as the store has it; nil where no file of the space's has that
// name (at). What the store couldn't look at (an unreadable folder, a
// link on the way, a folder at its name) refuses the move
// (msgMoveUploadUnreadable): never "not an upload", which would move the
// page with a link to a file its new readers can't open.
func (l uploadLooks) source(slug string, u shownUpload) (*storage.FileInfo, error) {
	look := l.at(u.place, u.file)
	if look == nil {
		return nil, nil
	}
	if look.err != nil {
		oplog.Logf("a move of %s can't look at %s: %v", slug, look.rel, look.err)
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgMoveUploadUnreadable, slug, look.rel)
	}
	return &look.file, nil
}

// names: the names in p's uploads, whatever has them (a link and a folder
// with a file in it too, which refuse a move: source); nil where the
// store couldn't list them all, so every name is asked for.
func (l uploadLooks) names(p place.Place) uploadNames {
	names, listed := l.listed[p]
	if listed {
		return names
	}
	names = uploadNames{}
	if folder, ok := l.pg.KeptFolder(p); ok {
		err := l.pg.FileStore().Entries(context.Background(), storage.Under(folder), func(e storage.Entry) bool {
			name, _, _ := strings.Cut(strings.TrimPrefix(e.Rel, folder+"/"), "/")
			names = append(names, name)
			return true
		})
		if err != nil {
			oplog.Logf("a move can't list %s, so it looks each name up: %v", folder, err)
			names = nil
		}
		slices.Sort(names)
	}
	l.listed[p] = names
	return names
}

// there: what the text of the page slug in the place from (host: the
// wiki's own) asks of the files there: exists, whether target, an
// upload's address or a link relative to the page (ResolveUpload), names
// one (at); a file the store couldn't look at counts as there, so the
// move asks for it and refuses (source) rather than read its link short.
func (l uploadLooks) there(slug string, from place.Place, host string) uploadsThere {
	return uploadsThere{exists: func(target string) bool {
		if r, ok := ParseUploadRef(target, host); ok {
			p, _ := l.pg.AddressedPlace(r.Folder)
			return l.at(p, r.File) != nil
		}
		name, ok := pagefiles.ResolveUploadIn(l.pg.Layout(), from, slug, target)
		return ok && l.at(uploadsPlace(from), name) != nil
	}, longer: longerNames(host, func(folder string) uploadNames {
		p, _ := l.pg.AddressedPlace(folder)
		return l.names(p)
	})}
}

// shownUpload: a file of a place's uploads a page links to (uploadLinks):
// the place's folder as the link's address names it, the place, the file.
type shownUpload struct {
	folder string
	place  place.Place
	file   string
}

// uploadLinks: the files that text, the page slug's in the place from,
// links to (uploadRefs; host: the wiki's own), outside code, each once,
// in the order they come, of the uploads of the place from or of a place
// with the same people (Place.SamePeople: a private space's page shows
// its user's personal uploads, as an adopted folder's pages do, and those
// of their other private spaces); and those of from's own its relative
// links reach (relativeUploadRefs, resolved with slug: ResolveUpload).
// there: of the files there, for the page.
func (pg *Pages) uploadLinks(text, slug string, from place.Place, host string, there uploadsThere) []shownUpload {
	masked, _ := mdtext.MaskCode(text)
	var files []shownUpload
	added := map[shownUpload]bool{}
	add := func(u shownUpload) {
		if !added[u] {
			files, added[u] = append(files, u), true
		}
	}
	refs := uploadRefs(masked, host, there)
	for _, r := range refs {
		if p, _ := pg.AddressedPlace(r.Folder); p.SamePeople(from) {
			add(shownUpload{r.Folder, p, r.File})
		}
	}
	for _, r := range relativeBeside(masked, refs, there.exists) {
		name, ok := pagefiles.ResolveUploadIn(pg.Layout(), from, slug, r.link)
		if folder, addressed := uploadsPlace(from).AddressFolder(); ok && addressed {
			add(shownUpload{folder, uploadsPlace(from), name})
		}
	}
	return files
}

// relativeBeside: relativeUploadRefs of masked but those in the address of
// one of refs, its absolute ones (UploadRefs): what reads as a link in
// another's ?query is part of that address.
func relativeBeside(masked string, refs []UploadRef, there func(target string) bool) []relUploadRef {
	outer := refSpans(refs)
	return slices.DeleteFunc(relativeUploadRefs(masked, there), func(r relUploadRef) bool { return outer.hold(r.start, r.end) })
}

// UploadRef: a link to an upload in a page's text (UploadRefs): where its
// address is (start, end: the bytes it spans), the wiki's own address
// before it as written (Site; "" for a path alone), the space's folder
// ("spaces/dev"; "" for the main space's), the file's name, and what
// follows the name (Keep: a ?query, a #fragment), kept as it is, and
// whether it is in a raw-HTML tag's link attribute (HTML: one
// render.AttrLinks reads, or a srcset's value; Srcset), where what
// replaces it is to be escaped (AttrHref). Unlinked: found by
// UploadRefs' wide reading where the format reads no link
// (WalkFormatUploads), to be reported, never rewritten.
type UploadRef struct {
	start, end         int
	Site, Folder, File string
	Keep               string
	Addr               bool // in the /uploads/… form (UploadsPrefix)
	HTML, Srcset       bool
	Unlinked           bool
}

// uploadsAddrRE: an upload's address under UploadsPrefix (a space's:
// "main", "dev", "~alice", "~alice/journal"; never a task's), what a
// move writes for a file a page leaves behind (movedUploadHref), as
// OwnUploadRE one in its _assets/ form. The
// names are those place.GroupNameRE and UserNameRE allow; a "~"
// written %7E is not read in words.
var uploadsAddrRE = regexp.MustCompile(`(?:https?://[^\s()<>"'/]+)?/uploads/(?:~[a-z0-9-]+(?:/[a-z0-9-]+)?|[a-z0-9-]+)/[^\s()"'<>/]+`)

// UploadRefs: the links to uploads in masked (a page's text, code masked),
// in the order they come, none overlapping another: every form the wiki
// serves as a link to an upload, a path from the wiki's top or the wiki's
// own address before it (host), each read whole, as the page's links are
// (mdRefs, attrRefs): a markdown link's or image's target, bare or in angle
// brackets, with spaces in the name or percent-encoded (EncodeUploadLinks),
// with a title, a ?query or a #fragment after it; a reference's definition;
// a raw-HTML link attribute's value, each address of a srcset; a bare URL
// (viewedURLs); and, where no link stands, an address written out
// (wordsAddress), an autolink's too. A link's address with a space in it
// that the page shows no link for names nothing, never the file its first
// word names; one in words or a bare URL's the longest file there is
// (longerAddress). Another site's address is
// none, nor a path that only ends in one ("?to=/_assets/a.png"). A name with
// spaces the text around it can't tell is taken whole where exists says
// its file is there (place.SpacedUploadLinks).
func UploadRefs(masked, host string, exists func(target string) bool) []UploadRef {
	return uploadRefs(masked, host, uploadsThere{exists: exists})
}

// uploadRefs: UploadRefs, with what is known of the files there.
func uploadRefs(masked, host string, there uploadsThere) []UploadRef {
	links, read := mdRefs(masked, there.exists, nil)
	links = append(links, attrRefs(masked, true)...)
	var refs []UploadRef
	for _, l := range links {
		read = append(read, [2]int{l.start, l.end})
		if r, ok := parseLinkedUpload(masked, l, host); ok {
			refs = append(refs, r)
		}
	}
	words := &wordsWalk{s: masked, values: render.AttrValues([]byte(masked)), there: there, next: map[string]*nextByte{}}
	for _, l := range viewedURLs(words, read) {
		read = append(read, [2]int{l.start, l.end})
		if r, ok := parseLinkedUpload(masked, l, host); ok {
			refs = append(refs, r)
		}
	}
	refs = append(refs, wordsUploadRefs(words, host, read)...)
	slices.SortStableFunc(refs, func(a, b UploadRef) int { return a.start - b.start })
	markInHTML(words.values, refs)
	end := 0
	return slices.DeleteFunc(refs, func(r UploadRef) bool {
		if r.start < end {
			return true
		}
		end = r.end
		return false
	})
}

// parseLinkedUpload: the link l of masked as one to an upload
// (ParseUploadRef). In raw HTML the file is the one its decoded value
// names, what follows the name (Keep) as it is written, or escaped where
// the value as written reads as another name ("A&amp;B.png").
func parseLinkedUpload(masked string, l relUploadRef, host string) (UploadRef, bool) {
	if l.unshown || l.overlong() {
		return UploadRef{}, false
	}
	r, ok := ParseUploadRef(l.link, host)
	if !ok {
		return UploadRef{}, false
	}
	if l.html {
		if raw, ok := ParseUploadRef(masked[l.start:l.end], host); ok && raw.File == r.File {
			r.Keep = raw.Keep
		} else {
			r.Keep = escapedKeep(r.Keep)
		}
	}
	r.start, r.end = l.start, l.end
	return r, true
}

// escapedKeep: keep, what follows a file's name in an attribute's decoded
// value, escaped for one, its blanks as references too, so that they end
// no value without quotes.
func escapedKeep(keep string) string {
	return strings.NewReplacer(" ", "&#32;", "\t", "&#32;", "\n", "&#32;", "\f", "&#32;", "\r", "&#32;").Replace(html.EscapeString(keep))
}

// viewedURLs: the bare URLs of the text as the page view links them
// (render.LinkifiedURLs: "Bob's.pdf" whole, a sentence's "." after one
// left out), an upload's on to the longest file there is (longerAddress),
// outside what was read as a link's (read: spans). Not one in a tag's
// value, nor after a quote, "<", "[" or "=": what encloses it says where
// it ends (wordsAddress).
func viewedURLs(words *wordsWalk, read [][2]int) []relUploadRef {
	masked, read := words.s, slices.Clone(read)
	for _, v := range words.values {
		read = append(read, [2]int{v.Start, v.End})
	}
	links := newTextSpans(read)
	var urls []relUploadRef
	for _, u := range render.LinkifiedURLs(masked) {
		start, end := u[0], u[1]
		if start > 0 && strings.IndexByte(`"'<[=`, masked[start-1]) >= 0 || links.overlap(start, end) {
			continue
		}
		end = words.longerAddress(start, end)
		urls = append(urls, relUploadRef{start: start, end: end, link: masked[start:end]})
	}
	return urls
}

// wordsUploadRefs: the uploads whose addresses are written out in the text
// (wordsAddress) outside what was read as a link's (read: spans), in order.
func wordsUploadRefs(words *wordsWalk, host string, read [][2]int) []UploadRef {
	var found [][]int
	for _, re := range []*regexp.Regexp{place.OwnUploadRE, uploadsAddrRE} {
		found = append(found, re.FindAllStringIndex(words.s, -1)...)
	}
	slices.SortStableFunc(found, func(a, b []int) int { return a[0] - b[0] })
	links := newTextSpans(read)
	var refs []UploadRef
	at := 0 // the end of the address read last
	for _, m := range found {
		if m[0] < at || links.overlap(m[0], m[1]) {
			continue
		}
		end, ok := words.wordsAddress(m[0], m[1])
		if !ok {
			continue
		}
		if r, ok := ParseUploadRef(words.s[m[0]:end], host); ok {
			r.start, r.end, at = m[0], end, end
			refs = append(refs, r)
		}
	}
	return refs
}

// wordsAddress: where the address at start in the text ends, its first word
// at end, written out where no link stands: after a "<" or a quote only
// up to what closes it on its line, spaces and all; else, at a line's
// start, after a space or a "(", its first word; on from there to the
// longest file there is (longerAddress), or that word
// without a sentence's marks after it (unmarkedAddress). ok false: it names nothing (what
// opens it isn't closed before another link, a space follows the "<", it
// goes on into a folder or into a parenthesis of no file's name, or it is
// part of another address: "?to=", "[::1]", "#").
func (f *wordsWalk) wordsAddress(start, end int) (int, bool) {
	masked, word, ok, bare := f.s, end, true, false
	before := strings.TrimRight(masked[:start], " \t\r\n")
	switch {
	case strings.HasSuffix(before, "<"):
		return f.closedAddress(start, end, ">", len(before) == start)
	case start == 0 || len(before) < start || masked[start-1] == '(':
		ok, bare = end == len(masked) || masked[end] != '/', true
	default:
		q := masked[start-1 : start]
		word, ok = f.closedAddress(start, end, q, q == `"` || q == "'")
	}
	if !ok {
		return 0, false
	}
	longer := f.longerAddress(start, word)
	if longer > word || word < len(masked) && masked[word] == '(' {
		return longer, longer > word
	}
	if bare {
		word = f.unmarkedAddress(start, end)
	}
	return word, true
}

// closedAddress: the end of the address at start in the text, its first
// word at word, before closer on its line and in its attribute's value;
// ok false where opened is,
// another link opens before it, or it goes on into a folder.
func (f *wordsWalk) closedAddress(start, word int, closer string, opened bool) (int, bool) {
	if !opened {
		return 0, false
	}
	end := f.find(closer, start)
	if end == len(f.s) || end > f.valueEnd(start) || f.find("\n", start) < end || f.find("](", start)+2 <= end {
		return 0, false
	}
	if i := strings.IndexAny(f.s[min(word, end):end], "/?#"); i >= 0 && f.s[word+i] == '/' &&
		!strings.ContainsAny(f.s[start:word], "?#") {
		return 0, false
	}
	return start + len(strings.TrimRight(f.s[start:end], " \t")), true
}

// markInHTML: refs (sorted) that are in raw HTML marked so
// (HTML): in one of values, any attribute's of a tag (render.AttrValues: a
// link attribute the render reads, data-src, title and the rest), Srcset
// too in a srcset's; a srcset= written outside a tag is text, and marks
// none.
func markInHTML(values []render.AttrValue, refs []UploadRef) {
	for _, v := range values {
		i := sort.Search(len(refs), func(i int) bool { return refs[i].start >= v.Start })
		for ; i < len(refs) && refs[i].start < v.End; i++ {
			if refs[i].end <= v.End {
				refs[i].HTML, refs[i].Srcset = true, refs[i].Srcset || v.Srcset
			}
		}
	}
}

// ParseUploadRef: target, an address as a page writes it, as a link to an
// upload: the wiki's own address before it kept (host; another site's is
// none), the space's folder, the file (percent-encoding read) and what
// follows its name. ok false for anything else.
func ParseUploadRef(target, host string) (UploadRef, bool) {
	var r UploadRef
	if i := strings.Index(target, "://"); i >= 0 {
		scheme, rest := strings.ToLower(target[:i]), target[i+3:]
		j := strings.IndexByte(rest, '/')
		if host == "" || scheme != "http" && scheme != "https" || j < 0 || !strings.EqualFold(rest[:j], host) {
			return UploadRef{}, false
		}
		r.Site, target = target[:i+3+j], rest[j:]
	}
	folder, name, addr, ok := place.UploadPath(target)
	if !ok {
		return UploadRef{}, false
	}
	r.Folder, r.Addr = folder, addr
	if k := strings.IndexAny(name, "?#"); k >= 0 {
		name, r.Keep = name[:k], name[k:]
	}
	if strings.ContainsRune(name, '/') {
		return UploadRef{}, false
	}
	if plain, err := url.PathUnescape(name); err == nil {
		name = plain // the name percent-encoded (UploadURL)
	}
	r.File = name
	return r, name != ""
}

// uploadCopyOf: where the copy of file (src, as the store has it) of the
// space a page leaves goes when the page slug takes it into to's: file's
// own name in to's uploads, or with a number where a different file has it
// or another copy of the move goes (claimed: rels). err names what stops
// it: something in the way (no folder where the uploads' folder is, no
// file under a file's name, a link on the way or at its place, anything
// the store couldn't look at), or a file that couldn't be compared with
// src (src unreadable).
func (pg *Pages) uploadCopyOf(slug string, to place.Place, file string, src storage.FileInfo, claimed map[string]bool) (uploadCopy, error) {
	files := pg.FileStore()
	// A file where the uploads' folder goes: in the way. Any other answer
	// (a folder, nothing, a look that failed) leaves it to the look at
	// each name below and to the landing, which expects each copy's name
	// absent: never written past.
	if folder, _ := pg.Layout().Uploads(to); folder != "" {
		if _, err := files.Stat(context.Background(), folder); err == nil {
			return uploadCopy{}, refusal.RefuseAs(refusal.RefusedConflict, msgMoveUploadInTheWay, slug, folder)
		}
	}
	base, ext := file, ""
	if i := strings.LastIndex(base, "."); i > 0 {
		base, ext = base[:i], base[i:]
	}
	for n := 1; ; n++ {
		name := file
		if n > 1 {
			name = base + "-" + strconv.Itoa(n) + ext
		}
		rel, ok := pg.UploadPath(to, name)
		if !ok {
			return uploadCopy{}, refusal.RefuseAs(refusal.RefusedConflict, msgMoveUploadInTheWay, slug, pagefiles.UploadRel(pg.Layout(), to, name))
		}
		c := uploadCopy{page: slug, Src: src.Rel, Rel: rel, to: to, size: src.Size}
		if claimed[rel] {
			continue
		}
		have, err := files.Stat(context.Background(), rel)
		switch {
		case errors.Is(err, storage.ErrNotExist):
			return c, nil
		case err != nil:
			oplog.Logf("a move of %s can't look at %s: %v", slug, rel, err)
			return uploadCopy{}, refusal.RefuseAs(refusal.RefusedConflict, msgMoveUploadInTheWay, slug, rel)
		case have.Size != src.Size:
			continue
		}
		same, err := shared.SameUploadBytes(files, src.Rel, have.Rel)
		if err != nil {
			oplog.Logf("a move of %s can't compare %s with %s: %v", slug, src.Rel, have.Rel, err)
			return uploadCopy{}, refusal.RefuseAs(refusal.RefusedConflict, msgMoveUploadUnreadable, slug, src.Rel)
		}
		if same {
			c.There, c.at = true, have.At
			return c, nil
		}
	}
}

// TakenText: text, the page oldSlug's in the place from as it moves to
// newSlug in the place to, with what it shows of the uploads re-pointed in
// one pass: its absolute links to the files it takes along (plan) at their
// copies, the wiki's address before one and what follows its name kept;
// its relative links (relativeUploadRefs), each resolved with oldSlug, as
// movedUploadHref writes them for newSlug (seen: whether every reader of
// to sees from, so an address may name it); links that resolve to no
// upload as written, as is the rest, code too. err: a link it can't write
// (no text it would write names another file).
func TakenText(plan UploadPlan, oldSlug, newSlug string, from, to place.Place, seen bool, text string) (string, error) {
	there := plan.takes(oldSlug, from)
	if !takesUploads(plan.layout, from, to) && plan.there != nil {
		there = plan.there(oldSlug, from) // no copies: a link left is read whole where its file is
	}
	out, err := walkUploads(text, plan.host, there, func(r UploadRef) (string, bool) {
		name, ok := plan.names[oldSlug][r.Folder+"/"+r.File]
		if !ok {
			return "", false
		}
		u := pagefiles.UploadURL(to, name)
		if r.Addr {
			u = pagefiles.UploadAddressURL(to, name)
		}
		if r.HTML {
			if esc, ok := AttrHref(u, r.Srcset); ok {
				u = esc
			}
		}
		return r.Site + u + r.Keep, true
	}, func(r relUploadRef) (string, bool, error) {
		name, ok := pagefiles.ResolveUploadIn(plan.layout, from, oldSlug, r.link)
		if !ok {
			return "", false, nil
		}
		href, ok := movedUploadHref(plan.layout, plan.names[oldSlug], newSlug, from, to, seen, name, r.link)
		if ok && href == r.link {
			return "", false, nil
		}
		if ok && r.html {
			href, ok = AttrHref(href, r.srcset)
		}
		if !ok {
			return "", false, fmt.Errorf("the link %q on %s to an upload can't be written for %s", r.link, oldSlug, newSlug)
		}
		return href, true, nil
	})
	if errors.Is(err, errUploadLinksOverlap) {
		return "", fmt.Errorf("%w on %s", err, oldSlug)
	}
	return out, err
}

// errUploadLinksOverlap: two links to uploads walkUploads would rewrite
// overlap, so no text it could write names only what each named.
var errUploadLinksOverlap = errors.New("two links to uploads overlap")

// walkUploads: text with its links to uploads outside code re-pointed in
// one pass, TakenText's walk with how a link is read and written left to
// its funcs: each absolute one (UploadRefs; host the wiki's own address,
// there: of the files there) is replaced by what abs returns where
// ok, then each relative one (relativeUploadRefs) by what rel returns
// where ok; rel's error stops the walk, as does errUploadLinksOverlap.
// The rest stays as written.
func walkUploads(text, host string, there uploadsThere, abs func(UploadRef) (string, bool), rel func(relUploadRef) (string, bool, error)) (string, error) {
	refs := func(masked string) []UploadRef { return uploadRefs(masked, host, there) }
	return walkUploadRefs(text, refs, there.exists, abs, rel)
}

// WalkFormatUploads: walkUploads for the format step (design-6c): only
// the absolute links to uploads at a link's position (formatUploadRefs)
// re-pointed by abs, relative ones as written; what the move's wider
// reading (UploadRefs) finds besides (an address in words, in an
// attribute that is no link's: alt, title, data-*, an inline style's
// url(), its quotes written as entities or not: quoteEntitiesRead)
// handed to abs too, marked Unlinked, for abs to report and leave. ok
// false, the text as it is, where two links overlap; no other failure is
// possible (no relative pass).
func WalkFormatUploads(text, host string, there func(target string) bool, abs func(UploadRef) (string, bool)) (string, bool) {
	refs := func(masked string) []UploadRef {
		linked := formatUploadRefs(masked, host, there)
		refs, spans := slices.Clone(linked), refSpans(linked)
		for _, w := range UploadRefs(quoteEntitiesRead(masked), host, there) {
			if !spans.overlap(w.start, w.end) {
				w.Unlinked = true
				refs = append(refs, w)
			}
		}
		slices.SortStableFunc(refs, func(a, b UploadRef) int { return a.start - b.start })
		return refs
	}
	out, err := walkUploadRefs(text, refs, there, abs, nil)
	if err != nil {
		return text, false
	}
	return out, true
}

// refSpans: where refs are.
func refSpans(refs []UploadRef) textSpans {
	spans := make([][2]int, len(refs))
	for i, r := range refs {
		spans[i] = [2]int{r.start, r.end}
	}
	return newTextSpans(spans)
}

// quoteEntityRE: a quote written as an HTML character reference, which
// the browser reads as the quote in an attribute's value (an inline
// style's url(&quot;…&quot;)).
var quoteEntityRE = regexp.MustCompile(`(?i)&(?:quot|apos|#0*3[49]|#x0*2[27]);`)

// quoteEntitiesRead: masked with each quote written as a reference
// (quoteEntityRE) read as the quote, spaces before it so every byte
// stays where it was: an address after one opens there, one before
// one ends there.
func quoteEntitiesRead(masked string) string {
	return quoteEntityRE.ReplaceAllStringFunc(masked, func(e string) string {
		return strings.Repeat(" ", len(e)-1) + `"`
	})
}

// formatUploadRefs: the absolute links to uploads in masked (a page's
// text, code masked) that stand where the format reads a link (formatLinkRefs:
// a markdown destination, a reference definition's, a raw-HTML link
// attribute's, each srcset's address, an autolink's URL, a bare URL the
// render links), in order; one with a space in the file's name whole
// where SpacedUploadLinks finds it (there), as UploadRefs does. A
// raw-HTML link is read decoded and marked HTML, so what replaces it is
// escaped. Of two found at one start (an autolink's URL, which the
// render's linkify reads on past its ">") the first is the link, as the
// format's link walk (WalkFormatLinks) takes it.
func formatUploadRefs(masked, host string, there func(target string) bool) []UploadRef {
	var refs []UploadRef
	for _, l := range formatLinkRefs(masked, there) {
		r, ok := ParseUploadRef(l.link, host)
		if !ok || len(refs) > 0 && refs[len(refs)-1].start == l.start {
			continue
		}
		r.start, r.end, r.HTML, r.Srcset = l.start, l.end, l.html, l.srcset
		refs = append(refs, r)
	}
	return refs
}

// walkUploadRefs: walkUploads' pass, the absolute links found by refs (in
// the text, code masked), the relative ones only where rel isn't nil.
func walkUploadRefs(text string, refs func(masked string) []UploadRef, there func(target string) bool, abs func(UploadRef) (string, bool), rel func(relUploadRef) (string, bool, error)) (string, error) {
	masked, stash := mdtext.MaskCode(text)
	type edit struct {
		start, end int
		with       string
	}
	var edits []edit
	found := refs(masked)
	for _, r := range found {
		if with, ok := abs(r); ok {
			edits = append(edits, edit{r.start, r.end, with})
		}
	}
	if rel != nil {
		for _, r := range relativeBeside(masked, found, there) {
			with, ok, err := rel(r)
			if err != nil {
				return "", err
			}
			if ok {
				edits = append(edits, edit{r.start, r.end, with})
			}
		}
	}
	slices.SortStableFunc(edits, func(a, b edit) int { return a.start - b.start })
	var b strings.Builder
	at := 0
	for _, e := range edits {
		if e.start < at {
			return "", errUploadLinksOverlap
		}
		b.WriteString(masked[at:e.start])
		b.WriteString(e.with)
		at = e.end
	}
	b.WriteString(masked[at:])
	return mdtext.UnmaskCode(b.String(), stash), nil
}

// takes: of the files there, for TakenText of the page oldSlug in the
// place from: whether target, an upload's address or a link relative to
// the page, names a file the plan takes along for it, so a spaced name
// the text around it can't tell is read whole where uploadLinks read it so.
func (plan UploadPlan) takes(oldSlug string, from place.Place) uploadsThere {
	taken, names := plan.names[oldSlug], map[string]uploadNames{}
	for _, key := range slices.Sorted(maps.Keys(taken)) {
		i := strings.LastIndexByte(key, '/')
		names[key[:i]] = append(names[key[:i]], key[i+1:])
	}
	return uploadsThere{exists: func(target string) bool {
		if r, ok := ParseUploadRef(target, plan.host); ok {
			_, ok = taken[r.Folder+"/"+r.File]
			return ok
		}
		name, ok := pagefiles.ResolveUploadIn(plan.layout, from, oldSlug, target)
		key, keyed := uploadKey(from, name)
		_, in := taken[key]
		return ok && keyed && in
	}, longer: longerNames(plan.host, func(folder string) uploadNames {
		if names[folder] == nil {
			return uploadNames{} // none taken
		}
		return names[folder]
	})}
}

// stagingPrefix: what begins the name of a copy a move has written and not
// yet put in place (stagedCopies): a dot file, which is no upload's name
// (UploadNamed), so nothing serves it while the move may still stop, and
// a start takes away what a move cut off left (DropStagedCopies).
const StagingPrefix = ".moving-"

// DropStagedCopies: at start, the copies a move wrote and didn't put in
// place (stagingPrefix: cut off by a kill or a crash, a move that never
// was made) are taken away from every uploads' folder, each said in the
// log; they were never served nor committed (the temp files of uploads'
// writes a kill cut off: SweepAtStart).
func (pg *Pages) DropStagedCopies() {
	for _, glob := range pg.Layout().UploadFolderGlobs() {
		dirs, _ := filepath.Glob(filepath.Join(pg.Cfg.Data, filepath.FromSlash(glob)))
		for _, dir := range dirs {
			staged, _ := filepath.Glob(filepath.Join(dir, StagingPrefix+"*"))
			for _, f := range staged {
				if err := os.Remove(f); err == nil {
					oplog.Logf("took away %s, a moved page's copy its move left unplaced", f)
				}
			}
		}
	}
}

// untracked: those of paths (in the wiki's folder) its history never
// took in (storage.UntrackedOf: git's index doesn't have them), asked of
// each store's history (untrackedOf); all of them where a wiki kept whole
// (place.OneStore) has no history (no .git, folder or gitdir file:
// history.HasGitDir) (SweepAtStart).
func (pg *Pages) untracked(paths []string) []string {
	rels := make([]string, len(paths))
	of := make(map[string]string, len(paths))
	for i, p := range paths {
		rel, _ := filepath.Rel(pg.Cfg.Data, p)
		rels[i] = filepath.ToSlash(rel)
		of[rels[i]] = p
	}
	var left []string
	for _, rel := range pg.untrackedOf(rels) {
		left = append(left, of[rel])
	}
	return left
}

// untrackedOf: those of rels the history of the store each is kept in
// never took in (storage.UntrackedOf), store by store: all of a store's
// where a wiki kept whole has no history; none of a store's where its
// history can't be asked (untrackedIn's error), nor any in none of the
// wiki's stores, which no history could say is kept, each said in the
// log: never read as "nothing tracked", and the other stores still
// asked. None where the stores can't be listed (Repositories' error).
func (pg *Pages) untrackedOf(rels []string) []string {
	layout := pg.Store.Layout()
	byKey := map[storage.StoreKey][]string{}
	for _, rel := range rels {
		if key, _, ok := pg.Store.StoreOf(rel); ok {
			byKey[key] = append(byKey[key], rel)
		}
	}
	var untracked []string
	asked := 0
	repos, err := pg.Store.Repositories()
	if err != nil {
		oplog.Logf("the wiki's stores can't be listed (%v): %d temp-like files are left", err, len(rels))
		return nil
	}
	for _, r := range repos {
		in := byKey[r.Key]
		if len(in) == 0 {
			continue
		}
		asked += len(in)
		got, err := pg.untrackedIn(r, layout, in)
		if err != nil {
			oplog.Logf("the store %q can't say whether it keeps %d temp-like files (%v): they are left", r.Folder, len(in), err)
			continue
		}
		untracked = append(untracked, got...)
	}
	if n := len(rels) - asked; n > 0 {
		oplog.Logf("%d temp-like files are in none of the wiki's stores, which could say whether they are kept: they are left", n)
	}
	return untracked
}

// untrackedIn: those of rels (the store r's) its history never took in;
// all of them where it has no .git and the wiki is kept whole in it (no
// history at all). An error where its history can't be asked: a .git
// that can't be looked at, none in a store of several (its repository
// gone, or not made yet), git not on PATH, a failed git.
func (pg *Pages) untrackedIn(r store.Repository, layout place.StoreLayout, rels []string) ([]string, error) {
	has, err := history.HasGitDir(r.Dir)
	switch {
	case err != nil:
		return nil, err
	case !has && layout == place.OneStore:
		return rels, nil
	case !has:
		return nil, errors.New("it has no repository")
	case !pg.Cfg.Caps.History:
		return nil, errors.New("git isn't on PATH")
	}
	h, err := pg.HistoryIn(r.Key)
	if err != nil {
		return nil, err
	}
	return storage.UntrackedOf(context.Background(), h, rels)
}
