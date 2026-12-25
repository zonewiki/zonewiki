package access

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/plaintest"
)

// guideKeptPut: r kept as read at at, as the wiki's guide's reading or, not
// wikis, as the spaces' guides'.
func guideKeptPut(ac *Access, wikis bool, r GuideReading, at time.Time) {
	if wikis {
		ac.GuidePulls.Lock()
		defer ac.GuidePulls.Unlock()
		ac.GuidePulls.Slugs, ac.GuidePulls.reading, ac.GuidePulls.at = map[string]bool{}, r, at
		return
	}
	ac.imports.Lock()
	defer ac.imports.Unlock()
	ac.imports.files, ac.imports.reading, ac.imports.at = map[string]bool{}, r, at
}

// guideKeptAt: when the reading guideKeptPut puts was read.
func guideKeptAt(ac *Access, wikis bool) time.Time {
	if wikis {
		return ac.GuidePulls.at
	}
	return ac.imports.at
}

// Both readings of the guides are kept alike: one of the last second is
// answered as it is, a failed one too (its places stay unread, never "no
// guides"); an older one and a forgotten one are read anew. A write of a
// guide or of a page either reading counts forgets both, one of another
// page neither.
func TestAGuideReadingIsKeptASecondFailedOrNot(t *testing.T) {
	ac := guidePartsWiki(t)
	accessByHand(t, ac, "main/wiki-guide.md", ptr("# Guide\n\n@notes/z.md\n"))
	accessByHand(t, ac, "main/notes/z.md", ptr("# Z\n"))
	file := func(rel string) string { return filepath.Join(ac.WikiRoot(), filepath.FromSlash(rel)) }
	failed, later := GuideReading{unlisted: errors.New("not listed")}, time.Now().Add(time.Hour)
	for _, c := range []struct {
		name  string
		wikis bool
		read  func() GuideReading
		pulls string // a page it pulls in
		guide func() bool
	}{
		{"the wiki's", true, ac.WikiGuideReading, "main/notes/z", func() bool { return ac.PlaceOf("main/notes/z").WikiGuide() }},
		{"the spaces'", false, ac.SpaceGuidesReading, "dev/style", func() bool { return ac.GuidePage("dev/style") }},
	} {
		asked := func(when string, unread bool) {
			t.Helper()
			r := c.read()
			if r.unreadAny() != unread || r.Counts(file(c.pulls+".md")) == unread || c.guide() == unread {
				t.Errorf("%s reading, %s: unread %v, counts %s %v, a guide's page %v; want unread %v", c.name, when, r.unreadAny(), c.pulls, r.Counts(file(c.pulls+".md")), c.guide(), unread)
			}
		}
		guideKeptPut(ac, c.wikis, failed, time.Now().Add(-time.Second))
		asked("a failed one a second old", false)
		if at := guideKeptAt(ac, c.wikis); time.Since(at) > time.Minute || time.Until(at) > 0 {
			t.Errorf("%s reading, read anew, is kept as of %v", c.name, at)
		}
		good := c.read()
		for _, touched := range []string{"dev/AGENTS.md", "main/wiki-guide.md", "main/notes/z.md", "dev/style.md"} {
			// Both kept for good, so that only the forgetting reads anew.
			guideKeptPut(ac, true, ac.WikiGuideReading(), later)
			guideKeptPut(ac, false, ac.SpaceGuidesReading(), later)
			ac.ForgetGuideReadings([]string{file("dev/b.md"), file(touched)})
			_ = c.read()
			if at := guideKeptAt(ac, c.wikis); !at.Before(later) {
				t.Errorf("%s reading isn't forgotten by a write of %s", c.name, touched)
			}
		}
		guideKeptPut(ac, c.wikis, failed, later)
		asked("a failed one kept", true)
		ac.ForgetGuideReadings([]string{file("dev/b.md")})
		asked("a failed one, another page written", true)
		ac.ForgetGuideReadings([]string{file("dev/AGENTS.md")})
		asked("a failed one forgotten", false)
		if now := c.read(); len(now.steps) != len(good.steps) {
			t.Errorf("%s reading pulls in %v, before %v", c.name, now.steps, good.steps)
		}
	}
}

// A reading that fails as it is read anew is kept its second as one that
// didn't: asked again, its places stay unread. What was missed is in the log
// by the spaces' reading alone.
func TestAGuideReadingThatFailsIsKept(t *testing.T) {
	ac := guidePartsWiki(t)
	guidePartsUnlisted(t, ac, "main")
	for name, wikis := range map[string]bool{"the wiki's": true, "the spaces'": false} {
		read := ac.SpaceGuidesReading
		if wikis {
			read = ac.WikiGuideReading
		}
		before := time.Now()
		var r GuideReading
		said := plaintest.StderrOf(t, func() { r = read() })
		if !r.unreadAny() {
			t.Fatalf("%s reading of a main space that can't be listed didn't fail", name)
		}
		if logged := strings.Contains(said, "the guides "); logged != (!wikis) {
			t.Errorf("%s failed reading, in the log %v: %q", name, logged, said)
		}
		at := guideKeptAt(ac, wikis)
		if at.Before(before) {
			t.Errorf("%s failed reading isn't kept: as of %v", name, at)
		}
		guideKeptPut(ac, wikis, read(), before.Add(time.Hour))
		if !read().unreadAny() || !guideKeptAt(ac, wikis).Equal(before.Add(time.Hour)) {
			t.Errorf("%s failed reading, kept, isn't what is asked", name)
		}
	}
}
