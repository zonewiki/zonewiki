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
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		return "", err
	}
	if err := WriteText(p, privateHomeText); err != nil {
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
		title, _, _ := wk.spaceWords(to)
		label := title.String()
		if to.Kind == OfSpace {
			label = wk.SpaceLabel(to) // a made space's title with its name: two of one title told apart
		}
		ask := wk.moveQuestion(map[string]string{slug: t})
		out = append(out, ShareTarget{t, label, ask.Text(), ask.Confirm(t)})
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

// shareUploads: oldSlug moved to newSlug (newPath) out of a user's private
// folder or a group's, to another place. It takes the uploads it shows with
// it, since those who see it there may not open them where they were: each
// file kept where the page was is copied to where it is now (_assets/, a
// group's or a user's; the other pages there keep theirs) and the page
// points at the copy. A file goes only where the page goes, never to more
// people: a page taken into a private folder or into a group's takes its
// files there too.
// A name taken by a different file there gets a number. Returns the files
// written, for the move's commit.
func (wk *Wiki) shareUploads(oldSlug, newSlug, newPath string) []string {
	from, to := wk.PlaceOf(oldSlug), wk.PlaceOf(newSlug)
	if _, keeps := to.uploads(); from.Folder() == "" || to == from || !keeps {
		return nil // a place no one sees: the files stay where they are, seen by no more people than before
	}
	text, err := ReadText(newPath)
	if err != nil {
		return nil
	}
	var written []string
	masked, stash := mdtext.MaskCode(text)
	masked = OwnUploadRE.ReplaceAllStringFunc(masked, func(m string) string {
		sub := OwnUploadRE.FindStringSubmatch(m)
		if sub[1]+"/"+sub[2] != from.Folder() {
			return m
		}
		file, err := url.PathUnescape(sub[3]) // the link has the name percent-encoded (uploadURL)
		if err != nil {
			return m
		}
		src, ok := wk.UploadPath(from, file)
		if !ok {
			return m // no upload of the place's: a link there, a name no upload has
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return m
		}
		name, ext := file, ""
		if i := strings.LastIndex(name, "."); i > 0 {
			name, ext = name[:i], name[i:]
		}
		dest, ok := wk.UploadPath(to, file)
		for n := 2; ok; n++ {
			if have, err := os.ReadFile(dest); err != nil || bytes.Equal(have, data) {
				break
			}
			dest, ok = wk.UploadPath(to, name+"-"+strconv.Itoa(n)+ext)
		}
		if !ok {
			return m // a link where it would go: it stays where it is
		}
		if !Exists(dest) {
			if os.MkdirAll(filepath.Dir(dest), 0o777) != nil || os.WriteFile(dest, data, 0o666) != nil {
				return m
			}
			written = append(written, dest)
		}
		return UploadURL(to, filepath.Base(dest))
	})
	if len(written) > 0 || masked != text {
		if n := mdtext.UnmaskCode(masked, stash); n != text && WriteText(newPath, n) == nil {
			written = append(written, newPath)
		}
	}
	return written
}
