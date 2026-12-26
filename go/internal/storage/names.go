// The name rules a store holds on every method: what a page's slug may be,
// handed to the store when it is opened (NameRules), and the rule every
// store holds beside them, whatever they say (NameRules.CleanRel).

package storage

import (
	"path"
	"strings"
	"unicode"
)

// NameRules: what a page's slug and a file's rel may be, handed to a store
// when it is opened, so that it applies exactly what the wiki applies
// above it (access's name rules) and the two cannot drift. A nil rule
// refuses every name. The store applies them on every method: a name they
// refuse is not there to a read and no page of a listing.
//
// BelowTop tells the store whether it sits below the wiki's top, which
// decides whether it skips a file system's own folders (CleanRel).
type NameRules struct {
	Page func(slug string) bool
	File func(rel string) bool
	// BelowTop: the store holds a folder below the wiki's top (a space's;
	// Below sets it), so a file system's own folder (lost+found) is to it
	// a folder like any other, which Page and File decide; false: it sits
	// at the wiki's top, where a mount puts those, and skips them. Today's
	// single store, and main's until the stores move to one per space,
	// sit at the top; after the move none does, and the setting goes away
	// with the old layout.
	BelowTop bool
}

// Below: the rules for a store that holds the wiki's folder prefix (""
// the whole wiki), whose names are those below it: each asks r of the
// wiki's name, prefix and "/" before it. A nil rule stays nil. Such a
// store is below the wiki's top: it doesn't skip a file system's own
// folders (CleanRel).
func (r NameRules) Below(prefix string) NameRules {
	if prefix == "" {
		return r
	}
	below := func(rule func(string) bool) func(string) bool {
		if rule == nil {
			return nil
		}
		return func(name string) bool { return rule(prefix + "/" + name) }
	}
	return NameRules{Page: below(r.Page), File: below(r.File), BelowTop: true}
}

// folderProbe: the page name a folder is judged by: a folder passes where
// a page directly in it could (FolderOK).
const folderProbe = "page"

// PageOK: slug is a clean rel (r.CleanRel) and Page accepts it.
func (r NameRules) PageOK(slug string) bool {
	return r.CleanRel(slug) && r.Page != nil && r.Page(slug)
}

// FolderOK: folder ("" the top) is one a page may lie in: the top, or a
// clean rel such that a page directly in it passes Page (no "_" or "."
// folder on the way, a "~" only where the users' folders have it).
func (r NameRules) FolderOK(folder string) bool {
	return folder == "" || r.PageOK(folder+"/"+folderProbe)
}

// FileOK: rel is a clean rel (r.CleanRel) and File accepts it.
func (r NameRules) FileOK(rel string) bool {
	return r.CleanRel(rel) && r.File != nil && r.File(rel)
}

// FileFolderOK: folder ("" the top) is one a file may lie in: the top, or
// a clean rel such that a file directly in it passes File (a page's
// folder, an uploads' folder).
func (r NameRules) FileFolderOK(folder string) bool {
	return folder == "" || r.FileOK(folder+"/"+folderProbe)
}

// CleanRel: rel is a clean slash path inside the wiki and not in what the
// store or the file system keeps for itself, as the wiki's top sees it
// (NameRules.CleanRel of rules at the top): the rule above the stores.
func CleanRel(rel string) bool { return NameRules{}.CleanRel(rel) }

// CleanRel: rel is a clean slash path inside the store and not in what
// the store or the file system keeps for itself: not empty, no leading
// "/", no backslash, no empty, "." or ".." part, no part that is .zone or
// .git (at any depth: a repository below the top is git's too) as any
// file system reads it (ownFolder), and, for a store at the wiki's top
// (r.BelowTop false), no first part that is a file system's own folder
// (fsFolders: a mount puts it at the wiki's top; below, it is a folder
// like any other, which the rules decide). Every store refuses any other
// name, whatever its Page and File say: a folder of these is never walked
// into, nor read. A plain rel (PlainRel) is one, told without the rest.
func (r NameRules) CleanRel(rel string) bool { return PlainRel(rel) || r.cleanRel(rel) }

// PlainRel: every part of rel is made of ASCII letters, digits, "-", "_"
// and "." alone, starts with a letter or a digit and doesn't end in ".":
// most names of a wiki, which a listing tells from the others in one look
// at their bytes. Such a rel is clean at any top (cleanRel says the same);
// one that isn't plain may be clean or not.
func PlainRel(rel string) bool {
	last := byte('/')
	for i := range len(rel) {
		c := rel[i]
		switch {
		case letterOrDigit(c):
		case last == '/' || c == '/' && last == '.' || c != '/' && c != '-' && c != '_' && c != '.':
			return false
		}
		last = c
	}
	return last != '/' && last != '.'
}

// letterOrDigit: c is an ASCII letter or digit.
func letterOrDigit(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}

// cleanRel: CleanRel's rule in full, for any rel. A new rule here must
// hold in PlainRel too, which CleanRel asks first.
func (r NameRules) cleanRel(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.ContainsRune(rel, '\\') || path.Clean(rel) != rel {
		return false
	}
	for i := 0; rel != ""; i++ {
		part, rest, _ := strings.Cut(rel, "/")
		if part == "" || part == "." || part == ".." || ownFolder(part) || i == 0 && !r.BelowTop && fsFolder(part) {
			return false
		}
		rel = rest
	}
	return true
}

// ownFolder: part is .git or .zone as some file system reads it: in any
// case (one that folds case reads .GIT as .git), with a code point it
// ignores (HFS+ drops the default-ignorable ones: .g\u200cit), with
// trailing dots or spaces (Windows drops them: ".git."), or as its 8.3
// short name (GIT~1, ZONE~1). Other short names (GI7EBA~1, made of a
// hash) and NTFS's streams (.git::$INDEX_ALLOCATION) are not seen: no
// store runs there yet.
func ownFolder(part string) bool {
	name := readAs(part)
	if strings.EqualFold(name, ".git") || strings.EqualFold(name, ".zone") {
		return true
	}
	short, n, ok := strings.Cut(name, "~")
	return ok && (strings.EqualFold(short, "git") || strings.EqualFold(short, "zone")) && n != "" && strings.Trim(n, "0123456789") == ""
}

// readAs: part as a file system that ignores some code points and trailing
// dots and spaces reads it: without them. It allocates only where part has
// a code point that isn't ASCII.
func readAs(part string) string {
	for _, r := range part {
		if r >= 0x80 {
			part = strings.Map(func(r rune) rune {
				if ignorable(r) {
					return -1
				}
				return r
			}, part)
			break
		}
	}
	return strings.TrimRight(part, ". ")
}

// ignorable: r is a code point some file system drops from a name: a
// default-ignorable one (Unicode's Other_Default_Ignorable_Code_Point, the
// format characters Cf and the variation selectors: a little more than
// Default_Ignorable_Code_Point, which only refuses a few names more).
func ignorable(r rune) bool {
	return unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Cf, unicode.Variation_Selector)
}

// fsFolders: the folders a file system makes for itself at its top, which
// a wiki's folder that is a file system's top holds and the server may not
// list (lost+found is root's): no page lies in them.
var fsFolders = []string{"lost+found", "System Volume Information", "$RECYCLE.BIN"}

// fsFolder: part is one of fsFolders, in any case, as a file system reads
// it (readAs).
func fsFolder(part string) bool {
	part = readAs(part)
	for _, f := range fsFolders {
		if strings.EqualFold(part, f) {
			return true
		}
	}
	return false
}
