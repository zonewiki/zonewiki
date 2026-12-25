package pages

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
)

// A markdown address written with escapes or character references names the
// file the page shows, read as the render writes it (goldmark's order: the
// escapes, then the references, then %XX), once; what follows the name
// stays as written where it can. In words, in code and in a name written
// with its spaces, which the render encodes as it is, nothing is read.
func TestAnEscapedUploadAddressNamesTheFileThePageShows(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		`![a](/uploads/dev/a\_b.png)`:                              "spaces/dev|a_b.png|",
		`![a](/uploads/dev/A&amp;B.png "T")`:                       "spaces/dev|A&B.png|",
		`![a](</spaces/dev/_assets/A&#38;B&#x20;c.png>)`:           "spaces/dev|A&B c.png|",
		"[a]\n\n[a]: /uploads/dev/a\\_b.png":                       "spaces/dev|a_b.png|",
		`[a](https\://wiki.example.org/_assets/a\(1\).png)`:        "|a(1).png|",
		`[a](\/uploads/dev/a.png)`:                                 "spaces/dev|a.png|",
		`[a](/uploads/dev/a\_b.png?x=1&amp;y=\(2\)#f)`:             "spaces/dev|a_b.png|?x=1&amp;y=%282%29#f",
		`[a](/uploads/dev/a.png?x=\*&y=1)`:                         `spaces/dev|a.png|?x=\*&y=1`,
		`[a](/uploads/dev/a.png&#63;q=\$1\|&#93;)`:                 "spaces/dev|a.png|?q=%241%7C%5D",
		`[a](/uploads/dev/A&amp;amp;B.png)`:                        "spaces/dev|A&amp;B.png|",
		`[a](/uploads/dev/A&B.png)`:                                "spaces/dev|A&B.png|",
		`[a](/uploads/dev/a%5C_b.png)`:                             `spaces/dev|a\_b.png|`,
		`[a](/spaces/dev/_assets/A&amp;B c.png)`:                   "spaces/dev|A&amp;B c.png|",
		`<img src="/uploads/dev/a\_b.png">`:                        "",
		`[a](/uploads/dev/f&#47;a.png)`:                            "",
		`[a](https&#58;//elsewhere.example.org/uploads/dev/a.png)`: "",
	} {
		var got []string
		for _, r := range uploadRefs(text, "wiki.example.org", uploadsThere{}) {
			got = append(got, r.Folder+"|"+r.File+"|"+r.Keep)
		}
		if strings.Join(got, "\n") != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

// A page moved to another space, one of alice's own or a group's, takes
// along the files its escaped addresses show, its links at the copies; the
// question to the group's readers names them. A move within the space
// leaves the text as written.
func TestAMoveTakesTheFilesOfEscapedAddressesOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		text := "![a](/uploads/~alice/journal/a\\_b.png) [c][r] | ![g](/uploads/~alice/journal/gone\\_x.png)\n\n" +
			"[r]: </spaces/~alice/journal/_assets/A&amp;B.png?v=1&amp;w=2> \"T\"\n"
		want := func(to string) string {
			return "![a](/uploads/" + to + "/a_b-2.png) [c][r] | ![g](/uploads/~alice/journal/gone\\_x.png)\n\n" +
				"[r]: </spaces/" + to + "/_assets/A%26B.png?v=1&amp;w=2> \"T\"\n"
		}
		pg := wiki(t, map[string]string{moveTopFrom + "/a": text, moveTopFrom + "/b": text})
		moveOwnFiles(t, pg, map[string]string{
			"~/alice/journal/_assets/a_b.png": "underscore", "~/alice/journal/_assets/A&B.png": "ampersand",
			"~/alice/home/_assets/a_b.png": "home's", "dev/_assets/a_b.png": "dev's",
		})
		ph, alice := sharedtest.HoldPages(t, pg), access.AsUser("alice")
		moveOwnPage(t, pg, ph, moveTopFrom+"/a", moveTopFrom+"/f/a")
		moveOwnHolds(t, pg, map[string]string{moveTopFrom + "/f/a.md": text})
		moveOwnPage(t, pg, ph, moveTopFrom+"/f/a", "~/alice/home/a")
		plan, err := pg.PlanUploads(map[string]string{moveTopFrom + "/b": "dev/b"})
		if want := []string{"dev/_assets/a_b-2.png:false", "dev/_assets/A&B.png:false"}; err != nil || !slices.Equal(copiesSaid(plan), want) {
			t.Errorf("copies %q, %v, want %q", copiesSaid(plan), err, want)
		}
		if _, _, err := pg.RenamePageOp(ph, alice, moveTopFrom+"/b", "dev/b", "", yesTo(pg, alice, moveTopFrom+"/b", "dev/b")); err != nil {
			t.Fatal(err)
		}
		moveOwnHolds(t, pg, map[string]string{
			"~/alice/home/a.md": want("~alice"), "dev/b.md": want("dev"),
			"~/alice/home/_assets/a_b-2.png": "underscore", "~/alice/home/_assets/A&B.png": "ampersand",
			"dev/_assets/a_b-2.png": "underscore", "dev/_assets/A&B.png": "ampersand",
			"~/alice/journal/_assets/a_b.png": "underscore",
		})
	})
}
