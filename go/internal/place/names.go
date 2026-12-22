// The words and patterns of names: what a user, a group and a space may be
// called, and the words that are no one's name.

package place

import (
	"regexp"
	"strings"
	"unicode"
)

// EveryoneEntry, AdminsEntry: the two words an entry may be besides a name:
// every user of the wiki, whoever has the admin role.
const (
	EveryoneEntry = "everyone"
	AdminsEntry   = "admins"
)

// IndexPage: the name of a folder's index page, and of the wiki's home.
const IndexPage = "index"

// IndexOf: the slug of folder's index page, folder/index; the wiki's home
// (IndexPage) for the top folder "".
func IndexOf(folder string) string {
	if folder == "" {
		return IndexPage
	}
	return folder + "/" + IndexPage
}

// PrivateSpaceName: name can be a private space's, its folder's in its
// user's: a space's name (SpaceName: never empty, no "/", no "." or "_"
// first, so no Zonewiki folder such as _tasks or _assets, none of the
// words that name a place), and not index, the name of a space's home.
func PrivateSpaceName(name string) bool { return SpaceName(name) && name != IndexPage }

// MakeablePrivateSpaceName: name can be a new private space's, the name
// at every door that makes or names one: a private space's name
// (PrivateSpaceName) and not home, the key of its user's personal space
// (personalSpaceName), which a private space of that name would have no
// folder of its own beside. PrivateSpaceName still reads one made so
// before.
func MakeablePrivateSpaceName(name string) bool {
	return PrivateSpaceName(name) && name != personalSpaceName
}

// GroupNameRE: what a group (and a made space) may be called. Groups
// (docs/spec/users.md): who belongs together is said once, for
// whatever is for some and not for all (a task list for a group, a group's
// folder of pages): on the users (groups in a user's section), or by the
// groups a group is made of ([group product] includes = dev, design: who is
// in dev or in design is in product, and so on through what those include).
// A group is its name; one nobody is in has no members, and is no error.
var GroupNameRE = regexp.MustCompile(`^[` + nameClass + `][` + nameClass + `-]{0,39}$`)

// UserNameRE: what a user may be called. A user's name is a folder name
// (spaces/~/<name>/), so letters, digits and inner hyphens.
var UserNameRE = regexp.MustCompile(`^[` + nameClass + `]+(-[` + nameClass + `]+)*$`)

// nameClass: the letters and digits of a group's, space's and user's name
// (GroupNameRE, UserNameRE), inside a regex's brackets; "-" goes between.
const nameClass = `a-z0-9`

// nameRuneRE: one rune of nameClass or "-" (NameRune).
var nameRuneRE = regexp.MustCompile(`^[` + nameClass + `-]$`)

// NameRune: r may be part of a group's, space's or user's name
// (GroupNameRE, UserNameRE): a small ASCII letter, a digit or "-". Any
// other rune ends such a name where text is read for one (a URL's
// segments in access).
func NameRune(r rune) bool { return nameRuneRE.MatchString(string(r)) }

// FoldName: name with its case folded as strings.EqualFold folds it, the
// one fold of a space's and a user's folder name: FoldName(a) ==
// FoldName(b) exactly where EqualFold(a, b), and a name a user or space
// may have (lowercase ASCII) is its own fold. Each letter becomes the
// small ASCII letter EqualFold takes it for (the Kelvin sign k, the long
// s s), else the smallest of the letters it takes it for: the dotted
// capital I (U+0130) stays itself, as EqualFold takes it for no i, where
// strings.ToLower would make it one. So PlaceOf reads a folder as a
// name's exactly where the store's Taken (EqualFold) counts it as that
// name's.
func FoldName(name string) string {
	return strings.Map(func(r rune) rune {
		if 'a' <= r && r <= 'z' {
			return r
		}
		low := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if 'a' <= f && f <= 'z' {
				return f
			}
			low = min(low, f)
		}
		return low
	}, name)
}

// MainSpaceName: the main space's name in a connection's limit (Less.Spaces,
// the form's choices), as in .zone/spaces/: no made space is called so.
const MainSpaceName = MainSpaceFile

// MainSpaceFile: the main space's file in .zone/spaces/, a list like a made
// space's, whose names are carried as theirs are.
const MainSpaceFile = "main"

// PrivateWord: a word no space may be called, since it stands for the
// asker's own place wherever a place is named (in:private, a list's
// address private/<list>): no folder.
const PrivateWord = "private"

// SharedWord: a word no space or group may be called, which once named the
// main space's lists beside a user's own of the same name: a list's address
// that holds it is no space's.
const SharedWord = "shared"

// PathNameClass: the letters, digits and marks of a path's name in free
// text (a commit message), with "_" (inside a regex's brackets), as
// PathNameRune reads them. It, PathRune and NameGoesOn are the one
// reading of a path's name in text: access's privateNameRE (OneStore)
// and StoreLayout.StoreWords (SpaceStores) read by them.
const PathNameClass = `\p{L}\p{N}\p{M}_`

// PathNameRune: r is of PathNameClass: a letter, digit or mark of any
// script ("Gehälter", "計画"), or "_".
func PathNameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_'
}

// PathRune: r may be part of a path's name in free text: PathNameRune,
// or one of "./-".
func PathRune(r rune) bool { return PathNameRune(r) || strings.ContainsRune("./-", r) }

// NameGoesOn: after a path found in free text, at a space, the name goes
// on: an upload's name may hold spaces ("Upload
// spaces/~/alice/_assets/Arztbrief März.pdf"), so the words after it are
// its until one that goes on with Zonewiki's message (" to ", " (MCP)" …).
func NameGoesOn(rest string) bool {
	if !strings.HasPrefix(rest, " ") || len(rest) < 2 {
		return false
	}
	for _, w := range []string{"to ", "into ", "as ", "and ", "in ", "from ", "("} {
		if strings.HasPrefix(rest[1:], w) {
			return false
		}
	}
	return true
}

// nameWordsEnd: where a name ending at end in text ends with the words
// it goes on in (NameGoesOn), at the latest with its line (NameLineEnd).
func nameWordsEnd(text string, end int) int {
	if !NameGoesOn(text[end:]) {
		return end
	}
	text = text[:NameLineEnd(text, end)]
	for NameGoesOn(text[end:]) {
		next := strings.IndexByte(text[end+1:], ' ')
		if next < 0 {
			next = len(text) - end - 1
		}
		end += 1 + next
	}
	return end
}

// NameLineEnd: where the line of text, a commit message, that holds at
// ends: the one end sure to be past a name standing there, which may
// hold anything but a control character. In the first paragraph that is
// the paragraph's end, as git reads it as one line, the subject; after it
// the first "\n" whose next line doesn't start with a space or a tab, as
// one that does goes on with a trailer.
func NameLineEnd(text string, at int) int {
	if end := firstParagraphEnd(text); at <= end {
		return end
	}
	for i := at; i < len(text); i++ {
		if text[i] == '\n' && !strings.HasPrefix(text[i+1:], " ") && !strings.HasPrefix(text[i+1:], "\t") {
			return i
		}
	}
	return len(text)
}

// firstParagraphEnd: the end of the last line of text's first paragraph,
// after any blank lines (a line of git's white space alone is blank).
func firstParagraphEnd(text string) int {
	end, from := 0, 0
	for line := range strings.SplitSeq(text, "\n") {
		blank := strings.Trim(line, " \t\r") == ""
		if blank && end > 0 {
			break
		}
		if from += len(line); !blank {
			end = from
		}
		from++
	}
	return end
}
