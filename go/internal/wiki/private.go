// The private home (docs/spec/users.md, Private pages): with users, each
// user's private folder has an index page, spaces/~<user>/index, the hub of
// their own sub-wiki. /private opens it (privateweb.go), making it first if
// it is missing (EnsurePrivateHome).

package wiki

import (
	"bytes"
	"errors"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/mdtext"
)

// privateHomeText is what a new private home holds.
const privateHomeText = "# Private\n\nPages in your private folder are hidden from the other users of this wiki.\n\n## Links\n\n"

// PrivateHomeSlug: user's private home ("spaces/~alice/index"), "" without users.
func (wk *Wiki) PrivateHomeSlug(user Asker) string {
	if folder := wk.PrivateFolder(user); folder != "" {
		return folder + "/index"
	}
	return ""
}

// isPrivateHome: slug is some user's private home (never renamed or deleted,
// like the wiki's own home). Without users spaces/ is an ordinary folder.
func (wk *Wiki) isPrivateHome(slug string) bool {
	p := wk.PlaceOf(slug)
	return p.Personal() && slug == p.home()
}

// EnsurePrivateHome makes user's private home when it is missing (committed
// in their name); returns its slug.
func (wk *Wiki) EnsurePrivateHome(user Asker) (string, error) {
	slug := wk.PrivateHomeSlug(user)
	if slug == "" {
		return "", nil
	}
	p := wk.SafePath(slug)
	if p == "" || Exists(p) {
		return slug, nil
	}
	text := privateHomeText
	if err := wk.writeFile(user, p, &text, nil); err != nil {
		return "", err
	}
	return slug, NotCommitted(wk.GitCommit(user.Name, "Create "+slug, p))
}

// GroupHomeText is what a new group's home holds: a line that asks what
// the group is for (a team, a project), and who sees its pages.
func GroupHomeText(group string) string {
	return "# " + group + "\n\n_What is this group for? A team, a project: say it here in a line or two._\n\n" +
		"Pages in this folder are seen and changed by whoever is in the group @" + group +
		", and by no one else in this wiki.\n\n## Links\n\n"
}

// isGroupHomeText: text is what Zonewiki wrote on group's home, now or before
// the home asked what the group is for; a rename writes the new name's.
func isGroupHomeText(text, group string) bool {
	return text == GroupHomeText(group) || text == "# "+group+
		"\n\nPages in this folder are seen and changed by whoever is in the group @"+group+
		", and by no one else in this wiki.\n\n## Links\n\n"
}

// GroupHomeSlug: the home of a group's folder ("spaces/dev/index").
func GroupHomeSlug(group string) string { return GroupFolder(group) + "/index" }

// GroupHomeURL: the URL of a group's home, the route GET /groups/{group}
// (groupRoute; the templates link it as the route too): a route's, spelled
// as it is registered, not the group's folder, which the route only
// happens to look like.
func GroupHomeURL(group string) string { return "/groups/" + url.PathEscape(group) }

// isGroupHome: slug is a group's home (never renamed or deleted, like the
// wiki's own home and a private one). Without users spaces/ is an ordinary
// folder.
func (wk *Wiki) isGroupHome(slug string) bool {
	p := wk.PlaceOf(slug)
	return p.ForMembers() && strings.EqualFold(path.Clean(slug), p.home())
}

// PagesIn: the pages in folder the request may see.
func (wk *Wiki) PagesIn(rq *Req, folder string) []PageFile {
	var out []PageFile
	for _, p := range rq.PageFiles(wk) {
		if strings.HasPrefix(p.Slug, folder+"/") && !wk.HiddenPage(rq, p.Slug) {
			out = append(out, p)
		}
	}
	return out
}

// ShareTarget: a space a page can go to by Share…, as the page menu's
// dialog offers it: the name it would have there, the space's title, and
// the move's question (moveQuestion), which the dialog shows beside it, so
// that choosing it is the yes.
type ShareTarget struct {
	Slug  string // where the page goes ("spaces/dev/notes/x", "notes/x")
	Title string // the space's title, a made one's with its name ("Dev (dev)", "the main space")
	Ask   string // what the move asks: who will see it, who no longer will
	// Confirm: the yes to that question (AskError.Confirm), which choosing it
	// sends: a question changed since is asked again.
	Confirm string
}

// ShareTargets: where the page menu's Share… would move slug for user
// (docs/spec/users.md, Who may move a page to another space): the spaces
// they write in but the page's own (the made spaces they are in, their
// personal space, the main space where they write there), each time the
// same path below the space's folder, each with its question. A move to
// another space is one rule whichever way it goes, so the page may be
// shared or taken back alike; none where there is no page to move: no
// users, a page user may not write, a home, or a note, which Move to wiki
// takes out of the folder. A new page is made where it belongs from the
// start (SharedNewOffer).
func (wk *Wiki) ShareTargets(user Asker, slug string) []ShareTarget {
	s := wk.Settings()
	from := wk.PlaceOf(slug)
	if s.Users[user.Name] == nil || wk.IsProtected(slug) || wk.IsQuicknote(slug) || !wk.CanWrite(user, slug) {
		return nil
	}
	rest := slug
	if f := from.Folder(); f != "" {
		if rest = strings.TrimPrefix(slug, f+"/"); rest == slug || rest == "" {
			return nil
		}
	}
	var folders []string
	for _, p := range wk.SpacePlaces(user) {
		folders = append(folders, p.Folder())
	}
	if own := wk.PrivateFolder(user); own != "" {
		folders = append(folders, own)
	}
	var out []ShareTarget
	for _, t := range append(prefixed(folders, rest), rest) {
		to := wk.PlaceOf(t)
		// Not onto a page that is there, nor where they may not write (a guide's
		// name), nor into a space a page's path inside its folder names.
		if p := wk.SafePath(t); to == from || p == "" || Exists(p) || !wk.CanWrite(user, t) ||
			(t == rest) != to.Shared() {
			continue
		}
		ask := wk.moveQuestion(map[string]string{slug: t})
		out = append(out, ShareTarget{t, wk.offeredTitle(to), ask.Text(), ask.Confirm(t)})
	}
	return out
}

// prefixed: rest in each of the folders.
func prefixed(folders []string, rest string) []string {
	out := make([]string, len(folders))
	for i, f := range folders {
		out[i] = f + "/" + rest
	}
	return out
}

// NewFromRE: a ?from= a link to a new page carries.
var NewFromRE = regexp.MustCompile(`^(?:private|group:[a-z0-9][a-z0-9-]{0,39})$`)

// GroupOffered: the group a for= or a ?from= names ("group:<name>",
// NewFromRE), when its place is one user sees (a group they are in): its
// name and its folder. ok false for anything else: what a form or a link
// names is offered only as far as the place answers for it.
func (wk *Wiki) GroupOffered(user Asker, who string) (group, folder string, ok bool) {
	g, named := strings.CutPrefix(who, "group:")
	if !named || !NewFromRE.MatchString(who) {
		return "", "", false
	}
	if p, there := wk.GroupPlace(g); there && p.Sees(wk, user) {
		return g, p.Folder(), true
	}
	return "", "", false
}

// SharedNewOffer: a new page opened from a link on one of the user's private
// pages (?from=private) or on a page of a group they are in
// (?from=group:<name>) that would be shared: the slug in that folder a link
// could name instead (the editor's note says so), and the group it would be
// for ("" for the user's own). "" when there is nothing to offer (not from
// such a page, no users, the page isn't a shared one, or that page exists).
func (wk *Wiki) SharedNewOffer(user Asker, slug, from string) (target, group string) {
	folder := ""
	if g, at, ok := wk.GroupOffered(user, from); ok {
		folder, group = at, g
	} else if from == "private" {
		folder = wk.PrivateFolder(user)
	}
	if folder == "" || !wk.PlaceOf(slug).Shared() {
		return "", ""
	}
	target = folder + "/" + slug
	if p := wk.SafePath(target); p == "" || Exists(p) {
		return "", ""
	}
	return target, group
}

// uploadPlan: what the pages of a move take along of the uploads they show
// (planUploads): the copies to make, each once, and for each page moved
// (its old slug) the name in its new space's uploads of each file it
// takes (takenText).
type uploadPlan struct {
	copies []uploadCopy
	names  map[string]map[string]string
}

// uploadCopy: one upload a move takes along: the page that takes it first
// (for what a failure says), the file it is copied from, the file the copy
// goes to and that file in the wiki as the space it goes to names it, and
// whether that file holds the same bytes already (it was there).
type uploadCopy struct {
	page, src, dest, rel string
	there                bool
}

// copyKey: a file taken along into one space, which a move copies once
// however many of its pages, and links, show it.
type copyKey struct {
	src string
	to  Place
}

// takesUploads: a page moving from one place to another takes the uploads
// it shows along: two different places, both keeping uploads (no one's
// keeps none: its files stay, seen by no more people than before).
func takesUploads(from, to Place) bool {
	_, fromKeeps := from.uploads()
	_, toKeeps := to.uploads()
	return from != to && fromKeeps && toKeeps
}

// uploadsRefused: why the pages moved (a slug and its new one) can't take
// the uploads they show along (planUploads), nil when they can. Asked by
// the moves' checks beside movePullsRefused and by a space's end, so that
// such a move is refused before its question is asked, and again by the
// move's write (moveWithLinks) before anything is written, for every door.
func (wk *Wiki) uploadsRefused(moved map[string]string) error {
	_, err := wk.planUploads(moved)
	return err
}

// planUploads: what the pages moved (a slug and its new one) take along of
// the uploads they show, outside code: each file kept in the space a page
// leaves (a user's, a made space's, the main space's _assets/) is copied
// into the uploads of the space it enters, once for the whole move, a name
// taken there by a different file getting a number (-2, -3 …). Nothing for
// a move within one space or from or into no one's (takesUploads); a link
// to a file of any other space, or to a name no file of the space has,
// stays as it is. No file's bytes are held: a file there under the same
// name is compared as it is read. err refuses the move: what is in the
// way where a copy goes, or a file of the space it leaves that can't be
// opened (uploadCopyOf), named in a space whoever moves the page writes in.
func (wk *Wiki) planUploads(moved map[string]string) (uploadPlan, error) {
	plan := uploadPlan{names: map[string]map[string]string{}}
	chosen, claimed := map[copyKey]string{}, map[string]bool{}
	for _, slug := range SortedKeys(moved) {
		from, to := wk.PlaceOf(slug), wk.PlaceOf(moved[slug])
		if !takesUploads(from, to) {
			continue
		}
		text, err := ReadText(wk.SafePath(slug))
		if err != nil {
			continue
		}
		for _, file := range uploadLinks(text, from) {
			src, ok := wk.UploadPath(from, file)
			if st, e := os.Lstat(src); !ok || e != nil || !st.Mode().IsRegular() {
				continue // no upload of the space's: a name no file has
			}
			key := copyKey{src, to}
			name, done := chosen[key]
			if !done {
				c, err := wk.uploadCopyOf(slug, from, to, file, src, claimed)
				if err != nil {
					return uploadPlan{}, err
				}
				name, chosen[key], claimed[c.dest] = filepath.Base(c.dest), filepath.Base(c.dest), true
				plan.copies = append(plan.copies, c)
			}
			if plan.names[slug] == nil {
				plan.names[slug] = map[string]string{}
			}
			plan.names[slug][file] = name
		}
	}
	return plan, nil
}

// uploadLinks: the files of the place from's uploads that text links to
// (OwnUploadRE), outside code, each once, in the order they come.
func uploadLinks(text string, from Place) []string {
	masked, _ := mdtext.MaskCode(text)
	var files []string
	for _, sub := range OwnUploadRE.FindAllStringSubmatch(masked, -1) {
		if sub[2] != from.Folder() {
			continue
		}
		if file, err := url.PathUnescape(sub[3]); err == nil && !slices.Contains(files, file) { // the link has the name percent-encoded (UploadURL)
			files = append(files, file)
		}
	}
	return files
}

// uploadCopyOf: where the copy of file (at src) of from's uploads goes when
// the page slug takes it into to's: file's own name in to's uploads, or
// with a number where a different file has it or another copy of the move
// goes (claimed). err names what stops it: src can't be opened, or there
// is something in the way (no folder where the uploads' folder is, no file
// under a file's name, a link on the way).
func (wk *Wiki) uploadCopyOf(slug string, from, to Place, file, src string, claimed map[string]bool) (uploadCopy, error) {
	f, err := os.Open(src)
	if err != nil {
		return uploadCopy{}, RefuseAs(RefusedConflict, msgMoveUploadUnreadable, slug, uploadRel(from, file))
	}
	st, err := f.Stat()
	_ = f.Close()
	if err != nil {
		return uploadCopy{}, RefuseAs(RefusedConflict, msgMoveUploadUnreadable, slug, uploadRel(from, file))
	}
	folder, _ := to.uploads()
	if fst, e := os.Lstat(filepath.Join(wk.wikiRoot(), filepath.FromSlash(folder))); e == nil && !fst.IsDir() {
		return uploadCopy{}, RefuseAs(RefusedConflict, msgMoveUploadInTheWay, slug, folder)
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
		dest, ok := wk.UploadPath(to, name)
		c := uploadCopy{page: slug, src: src, dest: dest, rel: uploadRel(to, name)}
		if !ok {
			return uploadCopy{}, RefuseAs(RefusedConflict, msgMoveUploadInTheWay, slug, c.rel)
		}
		if claimed[dest] {
			continue
		}
		have, err := os.Lstat(dest)
		switch {
		case os.IsNotExist(err):
			return c, nil
		case err != nil || !have.Mode().IsRegular():
			return uploadCopy{}, RefuseAs(RefusedConflict, msgMoveUploadInTheWay, slug, c.rel)
		case have.Size() == st.Size():
			same, err := sameBytes(src, dest)
			if err != nil {
				return uploadCopy{}, RefuseAs(RefusedConflict, msgMoveUploadInTheWay, slug, c.rel)
			}
			if same {
				c.there = true
				return c, nil
			}
		}
	}
}

// sameBytes: the files a and b hold the same bytes, read side by side a
// piece at a time.
func sameBytes(a, b string) (bool, error) {
	fa, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer fb.Close()
	ba, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		na, ea := io.ReadFull(fa, ba)
		nb, eb := io.ReadFull(fb, bb)
		if na != nb || !bytes.Equal(ba[:na], bb[:nb]) {
			return false, nil
		}
		endA := ea == io.EOF || ea == io.ErrUnexpectedEOF
		endB := eb == io.EOF || eb == io.ErrUnexpectedEOF
		switch {
		case ea != nil && !endA:
			return false, ea
		case eb != nil && !endB:
			return false, eb
		case endA || endB:
			return endA && endB, nil
		}
	}
}

// takenText: text, the page oldSlug's as it moves from the place from to
// to, with its links to the files it takes along (plan) pointing at their
// copies; the rest as it was, code too.
func takenText(plan uploadPlan, oldSlug string, from, to Place, text string) string {
	names := plan.names[oldSlug]
	if len(names) == 0 {
		return text
	}
	masked, stash := mdtext.MaskCode(text)
	masked = OwnUploadRE.ReplaceAllStringFunc(masked, func(m string) string {
		sub := OwnUploadRE.FindStringSubmatch(m)
		if sub[2] != from.Folder() {
			return m
		}
		file, err := url.PathUnescape(sub[3])
		if name, ok := names[file]; err == nil && ok {
			return sub[1] + UploadURL(to, name)
		}
		return m
	})
	return mdtext.UnmaskCode(masked, stash)
}

// shareUploads writes the copies a move takes along (planUploads), before
// the move writes anything else (moveWithLinks), each streamed from its
// file, none held whole: returns the files written, for the move's commit.
// One that fails (a full disk) stops the move: what was written of it is
// taken away again, a folder it made too, and the mover is told which copy
// failed, as the space it goes to names it; the cause goes to the log.
func shareUploads(plan uploadPlan) ([]string, error) {
	var written, made []string
	for _, c := range plan.copies {
		if c.there {
			continue
		}
		dir := filepath.Dir(c.dest)
		err := error(nil)
		if !IsDir(dir) {
			if err = os.MkdirAll(dir, 0o777); err == nil {
				made = append(made, dir)
			}
		}
		if err == nil {
			err = copyUpload(c.src, c.dest)
		}
		if err != nil {
			for _, w := range written {
				_ = os.Remove(w)
			}
			for _, d := range made {
				_ = os.Remove(d) // only when nothing else is in it
			}
			Logf("a move of %s takes %s along: %v", c.page, c.rel, err)
			return nil, writeFailed(msgMoveUploadNotWritten.With(c.page, c.rel).String(), errors.New("see Zonewiki's log"))
		}
		written = append(written, c.dest)
	}
	return written, nil
}

// copyUpload copies the file src to dest, a file that isn't there yet,
// streamed; one that fails is taken away again.
func copyUpload(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err == nil {
		err = out.Close()
	} else {
		_ = out.Close()
	}
	if err != nil {
		_ = os.Remove(dest) // what was written of it
	}
	return err
}
