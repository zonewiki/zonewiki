// The private home (docs/spec/users.md, Private pages): with users, each
// user's private folder has an index page, spaces/~/<user>/index, the hub of
// their own sub-wiki. /private opens it (privateweb.go), making it first if
// it is missing (EnsurePrivateHome).

package wiki

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"

	"zonewiki/internal/commitwords"
)

// privateHomeText is what a new private home holds.
const privateHomeText = "# Private\n\nPages in your private folder are hidden from the other users of this wiki.\n\n## Links\n\n"

// privateSpaceHomeText is what the home of a private space titled title
// holds when Zonewiki makes it: its title, a line that asks what it is
// for, and that its user alone sees its pages, as a made space's home
// says who sees its own (SpaceHomeText).
func privateSpaceHomeText(title string) string {
	return "# " + title + "\n\n_What is this space for? A journal, a job search: say it here in a line or two._\n\n" +
		"Pages in this space are seen by you alone, as every page of your Private is.\n\n## Links\n\n"
}

// PrivateHomeSlug: user's private home ("spaces/~/alice/index"), "" without users.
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
	return p.Personal() && slug == p.Home()
}

// PrivateSpaceHome: the home of user's private space name
// ("spaces/~/alice/journal/index"), their personal space's for ""
// (PrivateHomeSlug); "" where they have no such space, or no users. In
// its folder as its pages spell it, in any case as PlaceOf folds it
// (spaces/~/alice/Journal/index), and its index in any case where it
// holds one, so a first visit makes no second folder beside it.
func (wk *Wiki) PrivateSpaceHome(user Asker, name string) string {
	switch {
	case name == "":
		return wk.PrivateHomeSlug(user)
	case wk.PrivateSpaceTitle(user, name) == "":
		return ""
	}
	home := wk.PrivateFolder(user) + "/" + name + "/index"
	folder, found := len(home)-len("index"), home
	for _, p := range wk.SortedPages() {
		switch {
		case p.Slug == home:
			return home
		case strings.EqualFold(p.Slug, home):
			found = p.Slug
		case found == home && len(p.Slug) > folder && strings.EqualFold(p.Slug[:folder], home[:folder]):
			found = p.Slug[:folder] + "index"
		}
	}
	return found
}

// EnsurePrivateHome makes the home of user's private space name (their
// personal space's for "") when it is missing (committed in their name),
// with privateHomeText or privateSpaceHomeText; returns its slug, "" where they have no such space.
func (wk *Wiki) EnsurePrivateHome(user Asker, name string) (string, error) {
	slug := wk.PrivateSpaceHome(user, name)
	if slug == "" {
		return "", nil
	}
	p := wk.SafePath(slug)
	if p == "" || pagefiles.Exists(p) {
		return slug, nil
	}
	text := privateHomeText
	if name != "" {
		text = privateSpaceHomeText(wk.PrivateSpaceTitle(user, name))
	}
	if err := wk.writeFile(user, p, &text, nil); err != nil {
		return "", err
	}
	return slug, pagefiles.NotCommitted(wk.GitCommit(user.Name, commitwords.PageCreated.Say(slug), p))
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
func GroupHomeSlug(group string) string { return place.SpaceFolder(group) + "/index" }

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
	return p.ForMembers() && strings.EqualFold(path.Clean(slug), p.Home())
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
// private ones, the main space where they write there), each time the
// same path below the space's folder, each with its question (none
// between two of their private spaces, Place.SamePeople). A move to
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
	for _, p := range append(wk.SpacePlaces(user), wk.PrivatePlaces(user)...) {
		folders = append(folders, p.Folder())
	}
	var out []ShareTarget
	for _, t := range append(prefixed(folders, rest), rest) {
		to := wk.PlaceOf(t)
		// Not onto a page that is there, nor where they may not write (a guide's
		// name), nor into a space a page's path inside its folder names.
		if p := wk.SafePath(t); to == from || p == "" || pagefiles.Exists(p) || !wk.CanWrite(user, t) ||
			(t == rest) != to.Shared() {
			continue
		}
		out = append(out, wk.shareTarget(slug, t, to))
	}
	return out
}

// shareTarget: Share… of slug to t in the place to, with the move's
// question and its yes; between two private spaces of one user it asks
// nothing (Place.SamePeople), and the yes is the name alone.
func (wk *Wiki) shareTarget(slug, t string, to Place) ShareTarget {
	target := ShareTarget{t, wk.offeredTitle(to), "", t}
	if ask := wk.moveQuestion(map[string]string{slug: t}); ask != nil {
		target.Ask, target.Confirm = ask.Text(), ask.Confirm(t)
	}
	return target
}

// prefixed: rest in each of the folders.
func prefixed(folders []string, rest string) []string {
	out := make([]string, len(folders))
	for i, f := range folders {
		out[i] = f + "/" + rest
	}
	return out
}

// privateOffered: the folder of user's own a ?from= names (NewFrom):
// their personal folder for private, their private space name's for
// private:<name> while they have it; "" for anything else, a private space
// of the name they don't have too.
func (wk *Wiki) privateOffered(user Asker, from string) string {
	name, inSpace := strings.CutPrefix(from, "private:")
	folder := wk.PrivateFolder(user)
	switch {
	case folder == "" || from == "private":
		return folder
	case inSpace && NewFromRE.MatchString(from) && wk.Settings().Spaces().PrivateSpace(user.Name, name):
		return place.PrivateSpaceFolder(user.Name, name)
	}
	return ""
}

// NewFromRE: a ?from= a link to a new page carries.
var NewFromRE = regexp.MustCompile(`^(?:private(?::[a-z0-9][a-z0-9-]{0,39})?|group:[a-z0-9][a-z0-9-]{0,39})$`)

// GroupOffered: the group a for= or a ?from= names ("group:<name>",
// NewFromRE), when its place is one user sees (a group they are in): its
// name and its folder. ok false for anything else: what a form or a link
// names is offered only as far as the place answers for it.
func (wk *Wiki) GroupOffered(user Asker, who string) (group, folder string, ok bool) {
	g, named := strings.CutPrefix(who, "group:")
	if !named || !NewFromRE.MatchString(who) {
		return "", "", false
	}
	if p, there := wk.GroupPlace(g); there && wk.Sees(p, user) {
		return g, p.Folder(), true
	}
	return "", "", false
}

// SharedNewOffer: a new page opened from a link on one of the user's private
// pages (?from=private, or private:<name> from their private space name) or on a page of a group they are in
// (?from=group:<name>) that would be shared: the slug in that folder a link
// could name instead (the editor's note says so), and the group it would be
// for ("" for the user's own). "" when there is nothing to offer (not from
// such a page, no users, the page isn't a shared one, that page exists, or
// the user doesn't write there: a space they read alone).
func (wk *Wiki) SharedNewOffer(user Asker, slug, from string) (target, group string) {
	folder := ""
	if g, at, ok := wk.GroupOffered(user, from); ok {
		folder, group = at, g
	} else {
		folder = wk.privateOffered(user, from)
	}
	if folder == "" || !wk.PlaceOf(slug).Shared() {
		return "", ""
	}
	target = folder + "/" + slug
	if p := wk.SafePath(target); p == "" || pagefiles.Exists(p) || !wk.CanWrite(user, target) {
		return "", ""
	}
	return target, group
}
