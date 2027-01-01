// Which pages are guides, by their names alone: the wiki's guide and a
// folder's AGENTS.md or CLAUDE.md (GuidePage); and who may change one
// (GuideRefused). That a page's write asks here is access.go's
// (CanWrite); what the assistants are given of them, and the check before
// a write, mcpguides.go's.

package access

import (
	"path"
	"strings"
	"zonewiki/internal/place"
)

// GuideSlug: the user's guide for keeping this wiki, a page like any other.
// Its text is part of the instructions a client gets when it connects.
// Open to the doors: a constant: the page an assistant's instructions are
// read from.
//
//zone:door
const GuideSlug = "wiki-guide"

// WikiGuideSlug: the page of the wiki's guide as the user writes it, in the
// main space's folder: main/wiki-guide.
// Open to the doors as a pure function: a slug, nothing read.
//
//zone:door
func WikiGuideSlug() string { return path.Join(place.MainFolder(), GuideSlug) }

// GuideFiles: the names of a folder's guide, lowercase (AGENTS.md and
// CLAUDE.md in any case): written by who writes a guide where it is
// (GuideRefused), and what read_guides hands out.
var GuideFiles = map[string]bool{"agents.md": true, "claude.md": true}

// GuideAtTop: name is the file of one of the wiki's guide's own at the top
// of the main space's folder (wiki-guide, AGENTS.md, CLAUDE.md), in any
// case, as PlaceOf and FilePlaceOf take them (where file names don't tell
// case apart, Wiki-Guide.md is wiki-guide.md), but for its .md: a
// wiki-guide.MD is no page's file.
func GuideAtTop(name string) bool {
	return strings.HasSuffix(name, ".md") && (strings.EqualFold(name, GuideSlug+".md") || GuideFiles[strings.ToLower(name)])
}

// GuideRefused: slug is a guide (GuidePage) that user doesn't
// write (writesGuide): the wiki's guide is an admin's, a space's guide its
// owners', both in the browser alone (SharedGuide), a personal space's its
// user's. A guide is what an
// assistant is told to follow (mcpguides.go: the wiki's guide in its
// instructions, a folder's before a write there), so whoever writes it
// steers every assistant that reads it: a member, or an assistant that
// read a prompt injection, could have them copy what they read into the
// open.
func (ac *Access) GuideRefused(user Asker, slug string) bool {
	ac.GuideAsks.Add(1)
	return !ac.UnderBoth(user, func(u Asker) bool { return !ac.GuidePage(slug) || ac.writesGuide(ac.PlaceOf(slug), u) })
}

// GuidePage: slug is a guide: the wiki's (wiki-guide) or a folder's
// (AGENTS.md, CLAUDE.md), by its name alone, there or not yet: no text is
// read to tell, so no failed read leaves it open.
func (ac *Access) GuidePage(slug string) bool {
	clean := path.Clean(slug)
	// In any case: where file names don't tell case apart, Wiki-Guide is wiki-guide.
	return strings.EqualFold(clean, GuideSlug) || GuideFiles[strings.ToLower(path.Base(clean))+".md"] || ac.PlaceOf(slug).WikiGuide()
}

// SharedGuide: slug is a guide (GuidePage) that the assistants of more than
// one user may be given: one whose place isn't a user's own. By the place
// alone, never by who is in it now; a place that can't be told (no one's)
// is taken as shared.
// Open to the doors: a yes or no of a name, nothing read.
//
//zone:door
func (ac *Access) SharedGuide(slug string) bool {
	return ac.GuidePage(slug) && !ac.PlaceOf(slug).Personal()
}
