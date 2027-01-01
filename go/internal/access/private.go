// The private home (docs/spec/users.md, Private pages): each
// user's private folder has an index page, ~/<user>/home/index, the hub of
// their own sub-wiki. /private opens it (privateweb.go), making it first if
// it is missing (EnsurePrivateHome, content/pageops.go).

package access

import (
	"context"
	"net/url"
	"path"
	"regexp"
	"strings"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// PrivateHomeText is what a new home of a personal space titled title
// holds.
// Open to the doors: words alone, for the web to tell a home nobody wrote
// on yet.
//
//zone:door
func PrivateHomeText(title string) string {
	return "# " + title + "\n\nPages in your private folder are hidden from the other users of this wiki.\n\n## Links\n\n"
}

// PrivateSpaceHomeText is what the home of a private space titled title
// holds when Zonewiki makes it: its title, a line that asks what it is
// for, and that its user alone sees its pages, as a made space's home
// says who sees its own (SpaceHomeText).
func PrivateSpaceHomeText(title string) string {
	return "# " + title + "\n\n_What is this space for? A journal, a job search: say it here in a line or two._\n\n" +
		"Pages in this space are seen by you alone, as every page of your Private is.\n\n## Links\n\n"
}

// PrivateHomeSlug: user's private home ("~/alice/home/index"), "" for no
// user (PrivateFolder).
func (ac *Access) PrivateHomeSlug(user Asker) string {
	if folder := ac.PrivateFolder(user); folder != "" {
		return place.IndexOf(folder)
	}
	return ""
}

// IsPrivateHome: slug is some user's private home (never renamed or deleted,
// like the wiki's own home).
func (ac *Access) IsPrivateHome(slug string) bool {
	p := ac.PlaceOf(slug)
	return p.Personal() && slug == p.Home()
}

// PrivateSpaceHome: the home of user's private space name
// ("~/alice/journal/index", in its own store's folder as spelled: PlaceOf
// folds no case there), their personal space's for "" (PrivateHomeSlug);
// "" where they have no such space, or its name gives it no folder.
// Open to the doors: the asker's own space's home, by its name.
//
//zone:door
func (ac *Access) PrivateSpaceHome(user Asker, name string) string {
	switch {
	case name == "":
		return ac.PrivateHomeSlug(user)
	case ac.PrivateSpaceTitle(user, name) == "" || ac.PrivateFolder(user) == "":
		return ""
	}
	if dir, ok := place.PrivateSpaceFolder(user.Name, name); ok {
		return place.IndexOf(dir)
	}
	return ""
}

// GroupHomeText is what a new group's home holds: a line that asks what
// the group is for (a team, a project), and who sees its pages.
func GroupHomeText(group string) string {
	return "# " + group + "\n\n_What is this group for? A team, a project: say it here in a line or two._\n\n" +
		"Pages in this folder are seen and changed by whoever is in the group @" + group +
		", and by no one else in this wiki.\n\n## Links\n\n"
}

// GroupHomeSlug: the home of a group's folder ("dev/index").
// Open to the doors: read off the name alone: the page a group's route
// opens.
//
//zone:door
func (ac *Access) GroupHomeSlug(group string) string {
	return place.IndexOf(place.SpaceFolder(group))
}

// GroupHomeURL: the URL of a group's home, the route GET /groups/{group}
// (groupRoute; the templates link it as the route too): a route's, spelled
// as it is registered, not the group's folder, which the route only
// happens to look like.
// Open to the doors: a link's address, by the group's name alone.
//
//zone:door
func GroupHomeURL(group string) string { return "/groups/" + url.PathEscape(group) }

// IsGroupHome: slug is a group's home (never renamed or deleted, like the
// wiki's own home and a private one).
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
		if folder, ok := place.PrivateSpaceFolder(user.Name, name); ok {
			return folder
		}
	}
	return ""
}

// NewFromRE: a ?from= a link to a new page carries.
// Open to the doors: a ?from= is matched with it before anything is offered
// for it; it is never changed.
//
//zone:door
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
		return g, p.LinkedFolder(), true
	}
	return "", "", false
}

// SharedNewOffer: a new page opened from a link on one of the user's
// private pages (?from=private, or private:<name> from their private space
// name) or on a page of a group they are in (?from=group:<name>) that would
// be shared: the slug's name in the main folder (its rel inside main's store,
// StoreOf, where MainHolds) in that folder, which a link could name instead (the editor's note says
// so), and the group it would be for ("" for the user's own). "" when
// there is nothing to offer (not from such a page, the page isn't a shared
// one, that page exists or can't be told not to, or the user doesn't write
// there: a space they read alone).
// Open to the doors: the editor's note offers what this gives, only spaces
// the asker writes in.
//
//zone:door
func (ac *Access) SharedNewOffer(user Asker, slug, from string) (target, group string) {
	folder := ""
	if g, at, ok := ac.GroupOffered(user, from); ok {
		folder, group = at, g
	} else {
		folder = ac.privateOffered(user, from)
	}
	_, name, _ := place.StoreOf(slug)
	if folder == "" || !place.MainHolds(slug) || !ac.PlaceOf(slug).Shared() {
		return "", ""
	}
	target = folder + "/" + name
	// A page that may be there (the store can't say) is no page to offer.
	clean, _ := ac.SafeSlug(target)
	if there, err := storage.Exists(context.Background(), ac.PageStore(), clean); !ac.PageNamed(target) || there || err != nil || !ac.CanWrite(user, target) {
		return "", ""
	}
	return target, group
}
