package shared

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/place"
)

// js/layout.js, in the browser code built into the binary (BuiltInPublic),
// spells the folder layout the browser code needs (SPACES, USER_MARK, and
// USERS built from the two) once; they are package place's SpacesDir,
// UserMark and UsersDir, and the test fails when they drift apart.
func TestLayoutJSHoldsPlacesFolders(t *testing.T) {
	b, err := fs.ReadFile(BuiltInPublic, "js/layout.js")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"SPACES": place.SpacesDir, "USER_MARK": place.UserMark} {
		m := regexp.MustCompile(`(?m)^export const ` + name + ` = '([^']*)';`).FindSubmatch(b)
		if m == nil {
			t.Errorf("layout.js has no `export const %s = '…';`", name)
		} else if string(m[1]) != want {
			t.Errorf("layout.js %s = %q, place has %q", name, m[1], want)
		}
	}
	if place.UsersDir != place.SpacesDir+"/"+place.UserMark || !strings.Contains(string(b), "\nexport const USERS = `${SPACES}/${USER_MARK}`;\n") {
		t.Errorf("layout.js builds USERS otherwise than place builds UsersDir (%q)", place.UsersDir)
	}
}

// js/layout.js spells the names place.StoreOf reads a store per space by
// (js/mdtext.js storeOf): MAIN_SPACE, the words no space may be called
// (NoSpaceNames, SpaceName's), and GroupNameRE's and UserNameRE's patterns, INDEX_PAGE,
// and PERSONAL_SPACE, the personal space's in its user's folder;
// the test fails when they drift from package place's.
func TestLayoutJSHoldsPlacesSpaceNames(t *testing.T) {
	b, err := fs.ReadFile(BuiltInPublic, "js/layout.js")
	if err != nil {
		t.Fatal(err)
	}
	refused := []string{}
	for _, w := range place.NoSpaceNames {
		refused = append(refused, "'"+w+"'")
	}
	for line, want := range map[string]string{
		"MAIN_SPACE":     "'" + place.MainSpaceName + "'",
		"SPACE_NAME_RE":  "/" + place.GroupNameRE.String() + "/",
		"NO_SPACE_NAMES": "[" + strings.Join(refused, ", ") + "]",
		"USER_NAME_RE":   "/" + place.UserNameRE.String() + "/",
		"INDEX_PAGE":     "'" + place.IndexPage + "'",
		"PERSONAL_SPACE": "'" + strings.TrimPrefix(place.SpaceStores.LinkedFolder(place.Place{Kind: place.OfUser, Name: "alice"}), place.UserMark+"/alice/") + "'",
	} {
		if !strings.Contains(string(b), "\nexport const "+line+" = "+want+";\n") {
			t.Errorf("layout.js has no `export const %s = %s;`", line, want)
		}
	}
}

var (
	// publicComment: a comment of the browser code, /* … */ or // to the
	// line's end (after a space or at its start, so no URL's //).
	publicComment = regexp.MustCompile(`(?s:/\*.*?\*/)|(?:^|\s)//[^\n]*`)
	// publicSpaces: spaces/ as a string or a regexp spells it.
	publicSpaces = regexp.MustCompile(`(?i)spaces(?:/|\\/)`)
)

// No file of the browser code (BuiltInPublic) but js/layout.js spells a
// folder under spaces/: the others build it from layout.js's SPACES and
// USERS, so that a change of the layout is made in place and layout.js
// alone. The test fails for spaces/ (or spaces\/ in a regexp, in any
// case) outside a comment. Not seen: a path put together from parts that
// are no such text ('spaces' + '/').
func TestNoPublicFileSpellsAFolderUnderSpaces(t *testing.T) {
	var found []string
	err := fs.WalkDir(BuiltInPublic, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || p == "js/layout.js" {
			return err
		}
		b, err := fs.ReadFile(BuiltInPublic, p)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(publicComment.ReplaceAllString(string(b), ""), "\n") {
			if publicSpaces.MatchString(line) {
				found = append(found, p+": "+strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	if len(found) > 0 {
		t.Errorf("a file of public/ spells a folder under spaces/:\n%s\nBuild it from layout.js's SPACES, USER_MARK or USERS.", strings.Join(found, "\n"))
	}
}
