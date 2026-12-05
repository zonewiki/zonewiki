// The private home (docs/spec/users.md, Private pages): with users, each
// user's private folder has an index page, spaces/~<user>/index, the hub of
// their own sub-wiki. /private opens it (privateweb.go), making it first if
// it is missing (EnsurePrivateHome).

package wiki

import (
	"bytes"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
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

// shareUploads: oldSlug moved to newSlug (newPath) into another space. It
// takes the uploads it shows with it, since those who see it there may not
// open them where they were: each file kept in the space it left (the main
// space's _assets/ too) is copied to the uploads of the space it entered
// (the other pages there keep theirs) and the page points at the copy; a
// file of any other space stays where it is, and so does its link
// (takenUploads). A file goes only where the page goes, never to more
// people. Returns the files written, for the move's commit. What can't be
// copied refused the move before it was written (uploadsRefused); a copy
// that fails all the same (a full disk) is taken away again, said in the
// log, and the page keeps its links to the space it left.
func (wk *Wiki) shareUploads(user Asker, oldSlug, newSlug, newPath string) []string {
	text, err := ReadText(newPath)
	if err != nil {
		return nil
	}
	copies, n, err := wk.takenUploads(oldSlug, newSlug, text)
	if err != nil {
		Logf("%s moved to %s keeps its links to the files of the space it left: %s", oldSlug, newSlug, errDetail(err))
		return nil
	}
	var written []string
	for _, c := range copies {
		if c.there {
			continue
		}
		if err := writeCopy(c); err != nil {
			for _, w := range written {
				_ = os.Remove(w)
			}
			Logf("%s moved to %s keeps its links to the files of the space it left: %s can't be written (%v)", oldSlug, newSlug, c.dest, err)
			return nil
		}
		written = append(written, c.dest)
	}
	if n != text && wk.writeFile(user, newPath, &n, nil) == nil {
		written = append(written, newPath)
	}
	return written
}

// writeCopy writes an upload's copy where it goes (takenUploads), its
// folder made first.
func writeCopy(c uploadCopy) error {
	if err := os.MkdirAll(filepath.Dir(c.dest), 0o777); err != nil {
		return err
	}
	return os.WriteFile(c.dest, c.data, 0o666)
}

// uploadCopy: an upload a moving page takes along (takenUploads): its
// bytes, the file its copy goes to, and whether that file holds them
// already (another page took it along, or it was there).
type uploadCopy struct {
	data  []byte
	dest  string
	there bool
}

// uploadsRefused: why the pages moved (a slug and its new one) can't take
// the uploads they show along (takenUploads), nil when they can. Asked by
// the moves' checks beside movePullsRefused, so that such a move is refused
// before its question is asked, and again by the move's write
// (moveWithLinks) before anything is written, for every door.
func (wk *Wiki) uploadsRefused(moved map[string]string) error {
	for _, slug := range SortedKeys(moved) {
		text, err := ReadText(wk.SafePath(slug))
		if err != nil {
			continue
		}
		if _, _, err := wk.takenUploads(slug, moved[slug], text); err != nil {
			return err
		}
	}
	return nil
}

// takenUploads: what the page oldSlug, moving to newSlug with text, takes
// along of the uploads it shows, outside code: each file kept in the space
// it leaves (a user's, a made space's, the main space's _assets/) is copied
// into the uploads of the space it enters, a name taken there by a
// different file getting a number (-2, -3 …), and out is text with its
// links at the copies. Nothing for a move within one space, or from or into
// a place that keeps no uploads (no one's: the files stay, seen by no more
// people than before); a link to a file of any other space, or to a name
// no file of the space has, stays as it is. err refuses the move: what is
// in the way where a copy goes (something that is no folder where the
// uploads' folder is, something that is no file under a file's name, a
// link on the way), named in the space the page enters, or a file of the
// space it leaves that can't be read; whoever moves the page writes in
// both.
func (wk *Wiki) takenUploads(oldSlug, newSlug, text string) (copies []uploadCopy, out string, err error) {
	from, to := wk.PlaceOf(oldSlug), wk.PlaceOf(newSlug)
	_, fromKeeps := from.uploads()
	toFolder, toKeeps := to.uploads()
	if from == to || !fromKeeps || !toKeeps {
		return nil, text, nil
	}
	if st, e := os.Lstat(filepath.Join(wk.wikiRoot(), filepath.FromSlash(toFolder))); e == nil && !st.IsDir() {
		return nil, text, RefuseAs(RefusedConflict, msgMoveUploadInTheWay, oldSlug, toFolder)
	}
	taken := map[string]string{} // a copy's name in to's uploads: the file it is the copy of
	masked, stash := mdtext.MaskCode(text)
	masked = OwnUploadRE.ReplaceAllStringFunc(masked, func(m string) string {
		sub := OwnUploadRE.FindStringSubmatch(m)
		if err != nil || sub[2] != from.Folder() {
			return m
		}
		file, uerr := url.PathUnescape(sub[3]) // the link has the name percent-encoded (UploadURL)
		if uerr != nil {
			return m
		}
		src, ok := wk.UploadPath(from, file)
		if st, e := os.Lstat(src); !ok || e != nil || !st.Mode().IsRegular() {
			return m // no upload of the space's: a name no file has
		}
		data, rerr := os.ReadFile(src)
		if rerr != nil {
			err = RefuseAs(RefusedConflict, msgMoveUploadUnreadable, oldSlug, uploadRel(from, file))
			return m
		}
		var c uploadCopy
		var name string
		if c, name, err = wk.uploadCopyOf(oldSlug, to, file, data, taken); err != nil {
			return m
		}
		if taken[name] == "" {
			taken[name] = file
			copies = append(copies, c)
		}
		return sub[1] + UploadURL(to, name)
	})
	if err != nil {
		return nil, text, err
	}
	return copies, mdtext.UnmaskCode(masked, stash), nil
}

// uploadCopyOf: where the copy of file (its bytes data), an upload a page
// moving into the space to takes along (takenUploads), goes: file's own
// name in to's uploads, or with a number where a different file has it or
// another of the page's files is copied to it (taken). err names what is in
// the way there (oldSlug: the page).
func (wk *Wiki) uploadCopyOf(oldSlug string, to Place, file string, data []byte, taken map[string]string) (uploadCopy, string, error) {
	base, ext := file, ""
	if i := strings.LastIndex(base, "."); i > 0 {
		base, ext = base[:i], base[i:]
	}
	for n := 1; ; n++ {
		name := file
		if n > 1 {
			name = base + "-" + strconv.Itoa(n) + ext
		}
		if of := taken[name]; of != "" {
			if of == file {
				return uploadCopy{}, name, nil // copied for this page already
			}
			continue
		}
		dest, ok := wk.UploadPath(to, name)
		if !ok {
			return uploadCopy{}, "", RefuseAs(RefusedConflict, msgMoveUploadInTheWay, oldSlug, uploadRel(to, name))
		}
		st, err := os.Lstat(dest)
		switch {
		case os.IsNotExist(err):
			return uploadCopy{data: data, dest: dest}, name, nil
		case err != nil || !st.Mode().IsRegular():
			return uploadCopy{}, "", RefuseAs(RefusedConflict, msgMoveUploadInTheWay, oldSlug, uploadRel(to, name))
		}
		if have, err := os.ReadFile(dest); err != nil {
			return uploadCopy{}, "", RefuseAs(RefusedConflict, msgMoveUploadInTheWay, oldSlug, uploadRel(to, name))
		} else if bytes.Equal(have, data) {
			return uploadCopy{data: data, dest: dest, there: true}, name, nil
		}
	}
}
