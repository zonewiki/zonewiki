// The checks of adopt's A5 on the staged repository's head (design-8
// 4.2) that read its listing and its .gitattributes: git lists and reads
// (store.StagedRepo), these judge. The walk of the checkout (walk.go)
// saw only what was checked out; these see the history's head.

package adopt

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"zonewiki/internal/place"
	"zonewiki/internal/reformat"
	"zonewiki/internal/store"
)

// stagedSays: what each of TreeRefusals' rows says before its paths.
var stagedSays = map[string]string{
	"submodules": "the history's head has submodules (gitlinks), whose files aren't in it:",
	"special":    "the history's head has symlinks, which a space doesn't hold:",
	"tree":       "the history's head has a name at the top that Zonewiki keeps for itself:",
	"collision":  "the history's head has paths that are one where case is folded:",
	"filters":    "a .gitattributes in the history's head names a filter, an encoding, ident or a line ending, so its files aren't what git stores:",
}

// TreeRefusals: the submodules, special, tree and collision rows of
// the staged head's listing entries (every blob and gitlink, as
// ls-tree -r lists them), each row's paths named in one refusal; and the
// .gitattributes files of the listing, which the filters row reads
// (AttributesRefuse).
func TreeRefusals(entries []store.TreeEntry) (refused reformat.Refused, attributes []store.TreeEntry) {
	found := map[string][]string{}
	folded := map[string]string{} // a path or a folder on its way, folded, to its first spelling
	for _, e := range entries {
		top, _, _ := strings.Cut(e.Path, "/")
		switch {
		case e.Mode == "160000":
			found["submodules"] = append(found["submodules"], e.Path)
		case e.Mode == "120000":
			found["special"] = append(found["special"], e.Path)
		}
		if keptAtTop(top) {
			found["tree"] = append(found["tree"], e.Path)
		}
		if twin := foldedTwin(folded, e.Path); twin != "" {
			found["collision"] = append(found["collision"], twin+" and "+e.Path)
		}
		if path.Base(e.Path) == ".gitattributes" && e.Type == "blob" {
			attributes = append(attributes, e)
		}
	}
	for _, word := range []string{"submodules", "special", "tree", "collision"} {
		if paths := found[word]; len(paths) > 0 {
			refused = append(refused, reformat.Refusal{Word: word, Text: stagedSays[word] + " " + shown(paths)})
		}
	}
	return refused, attributes
}

// foldedTwin: a spelling of rel, or of a folder on its way, that folds
// (place.FoldName) as rel's does but is written otherwise, "" none;
// rel's parts noted in folded.
func foldedTwin(folded map[string]string, rel string) string {
	parts := strings.Split(rel, "/")
	for i := range parts {
		p := strings.Join(parts[:i+1], "/")
		f := place.FoldName(p)
		if first, ok := folded[f]; !ok {
			folded[f] = p
		} else if first != p {
			return first
		}
	}
	return ""
}

// AttributesRefuse: the refusal of the filters row for the
// .gitattributes files, each with its text as read, nil where none sets
// filter=, working-tree-encoding=, ident, eol= or text otherwise than
// unset. A tree attribute without a driver does nothing in git, but such
// a tree's files are not what its owner sees (LFS pointers). Each line's
// words after its pattern are read, a macro's ([attr]) too; no
// check-attr runs.
func AttributesRefuse(files map[string][]byte) reformat.Refused {
	var paths []string
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		if word := attributeSet(string(files[rel])); word != "" {
			paths = append(paths, fmt.Sprintf("%s (%s)", rel, word))
		}
	}
	if len(paths) == 0 {
		return nil
	}
	return reformat.Refused{{Word: "filters", Text: stagedSays["filters"] + " " + shown(paths)}}
}

// attributeSet: the first attribute of text that refuses, "" none.
func attributeSet(text string) string {
	for line := range strings.Lines(text) {
		words := strings.Fields(line)
		if len(words) < 2 || strings.HasPrefix(words[0], "#") {
			continue
		}
		for _, w := range words[1:] {
			name, _, valued := strings.Cut(w, "=")
			switch {
			case name == "filter" || name == "working-tree-encoding" || name == "eol":
				return w
			case (name == "text" || name == "crlf" || name == "ident") && (valued || w == name): // crlf: git's older text
				return w
			}
		}
	}
	return ""
}
