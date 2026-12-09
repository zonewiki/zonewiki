// The private home (docs/spec/users.md, Private pages): with users, each
// user's private folder has an index page, spaces/~/<user>/index, the hub of
// their own sub-wiki. /private opens it (privateweb.go), making it first if
// it is missing (EnsurePrivateHome, pageops.go).

package access

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// PrivateHomeText is what a new private home holds.
const PrivateHomeText = "# Private\n\nPages in your private folder are hidden from the other users of this wiki.\n\n## Links\n\n"

// PrivateSpaceHomeText is what the home of a private space titled title
// holds when Zonewiki makes it: its title, a line that asks what it is
// for, and that its user alone sees its pages, as a made space's home
// says who sees its own (SpaceHomeText).
func PrivateSpaceHomeText(title string) string {
	return "# " + title + "\n\n_What is this space for? A journal, a job search: say it here in a line or two._\n\n" +
		"Pages in this space are seen by you alone, as every page of your Private is.\n\n## Links\n\n"
}

// PrivateHomeSlug: user's private home ("spaces/~/alice/index"), "" without users.
func (ac *Access) PrivateHomeSlug(user Asker) string {
	if folder := ac.PrivateFolder(user); folder != "" {
		return folder + "/index"
	}
	return ""
}

// IsPrivateHome: slug is some user's private home (never renamed or deleted,
// like the wiki's own home). Without users spaces/ is an ordinary folder.
func (ac *Access) IsPrivateHome(slug string) bool {
	p := ac.PlaceOf(slug)
	return p.Personal() && slug == p.Home()
}

// PrivateSpaceHome: the home of user's private space name
// ("spaces/~/alice/journal/index"), their personal space's for ""
// (PrivateHomeSlug); "" where they have no such space, or no users. In
// its folder as its pages spell it, in any case as PlaceOf folds it
// (spaces/~/alice/Journal/index), and its index in any case where it
// holds one, so a first visit makes no second folder beside it.
func (ac *Access) PrivateSpaceHome(user Asker, name string) string {
	switch {
	case name == "":
		return ac.PrivateHomeSlug(user)
	case ac.PrivateSpaceTitle(user, name) == "":
		return ""
	}
	home := ac.PrivateFolder(user) + "/" + name + "/index"
	folder, found := len(home)-len("index"), home
	for _, p := range ac.SortedPages() {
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

// IsGroupHome: slug is a group's home (never renamed or deleted, like the
// wiki's own home and a private one). Without users spaces/ is an ordinary
// folder.
func (ac *Access) IsGroupHome(slug string) bool {
	p := ac.PlaceOf(slug)
	return p.ForMembers() && strings.EqualFold(path.Clean(slug), p.Home())
}

// Prefixed: rest in each of the folders.
func Prefixed(folders []string, rest string) []string {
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
func (ac *Access) privateOffered(user Asker, from string) string {
	name, inSpace := strings.CutPrefix(from, "private:")
	folder := ac.PrivateFolder(user)
	switch {
	case folder == "" || from == "private":
		return folder
	case inSpace && NewFromRE.MatchString(from) && ac.Settings().Spaces().PrivateSpace(user.Name, name):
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
func (ac *Access) GroupOffered(user Asker, who string) (group, folder string, ok bool) {
	g, named := strings.CutPrefix(who, "group:")
	if !named || !NewFromRE.MatchString(who) {
		return "", "", false
	}
	if p, there := ac.GroupPlace(g); there && ac.Sees(p, user) {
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
func (ac *Access) SharedNewOffer(user Asker, slug, from string) (target, group string) {
	folder := ""
	if g, at, ok := ac.GroupOffered(user, from); ok {
		folder, group = at, g
	} else {
		folder = ac.privateOffered(user, from)
	}
	if folder == "" || !ac.PlaceOf(slug).Shared() {
		return "", ""
	}
	target = folder + "/" + slug
	if p := ac.SafePath(target); p == "" || pagefiles.Exists(p) || !ac.CanWrite(user, target) {
		return "", ""
	}
	return target, group
}
