package access

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/plaintest"
)

// guideKeptPut: r kept in k as read at at.
func guideKeptPut(k *keptReading, r GuideReading, at time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.reading, k.at = r, at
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
		kept  *keptReading
		read  func() GuideReading
		pulls string // a page it pulls in
		guide func() bool
	}{
		{"the wiki's", &ac.wikiPulls, ac.WikiGuideReading, "main/notes/z", func() bool { return ac.PlaceOf("main/notes/z").WikiGuide() }},
		{"the spaces'", &ac.spacePulls, ac.SpaceGuidesReading, "dev/style", func() bool { return ac.GuidePage("dev/style") }},
	} {
		asked := func(when string, unread bool) {
			t.Helper()
			r := c.read()
			if r.unreadAny() != unread || r.Counts(file(c.pulls+".md")) == unread || c.guide() == unread {
				t.Errorf("%s reading, %s: unread %v, counts %s %v, a guide's page %v; want unread %v", c.name, when, r.unreadAny(), c.pulls, r.Counts(file(c.pulls+".md")), c.guide(), unread)
			}
		}
		guideKeptPut(c.kept, failed, time.Now().Add(-time.Second))
		asked("a failed one a second old", false)
		if at := c.kept.at; time.Since(at) > time.Minute || time.Until(at) > 0 {
			t.Errorf("%s reading, read anew, is kept as of %v", c.name, at)
		}
		good := c.read()
		for _, touched := range []string{"dev/AGENTS.md", "main/wiki-guide.md", "main/notes/z.md", "dev/style.md"} {
			// Both kept for good, so that only the forgetting reads anew.
			guideKeptPut(&ac.wikiPulls, ac.WikiGuideReading(), later)
			guideKeptPut(&ac.spacePulls, ac.SpaceGuidesReading(), later)
			ac.ForgetGuideReadings([]string{file("dev/b.md"), file(touched)})
			_ = c.read()
			if at := c.kept.at; !at.Before(later) {
				t.Errorf("%s reading isn't forgotten by a write of %s", c.name, touched)
			}
		}
		guideKeptPut(c.kept, failed, later)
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
	for name, kept := range map[string]*keptReading{"the wiki's": &ac.wikiPulls, "the spaces'": &ac.spacePulls} {
		read := ac.SpaceGuidesReading
		if kept == &ac.wikiPulls {
			read = ac.WikiGuideReading
		}
		before := time.Now()
		var r GuideReading
		said := plaintest.StderrOf(t, func() { r = read() })
		if !r.unreadAny() {
			t.Fatalf("%s reading of a main space that can't be listed didn't fail", name)
		}
		if logged := strings.Contains(said, "the guides "); logged != (kept == &ac.spacePulls) {
			t.Errorf("%s failed reading, in the log %v: %q", name, logged, said)
		}
		at := kept.at
		if at.Before(before) {
			t.Errorf("%s failed reading isn't kept: as of %v", name, at)
		}
		guideKeptPut(kept, read(), before.Add(time.Hour))
		if !read().unreadAny() || !kept.at.Equal(before.Add(time.Hour)) {
			t.Errorf("%s failed reading, kept, isn't what is asked", name)
		}
	}
}

// A write that forgets while a reading is being taken waits for it and
// forgets that one too: it may be of the files before the write, so the
// next ask reads anew.
func TestAForgetDuringAGuideReadingForgetsIt(t *testing.T) {
	t.Parallel()
	var k keptReading
	reading, goOn, forgotten := make(chan bool), make(chan bool), make(chan bool)
	read := make(chan GuideReading)
	go func() {
		read <- k.get(func(GuideReading) GuideReading {
			close(reading)
			<-goOn
			return GuideReading{missed: "before the write"}
		})
	}()
	<-reading
	go func() {
		k.forget()
		close(forgotten)
	}()
	select {
	case <-forgotten:
		t.Error("forgotten while the reading was still being taken")
	case <-time.After(20 * time.Millisecond):
	}
	close(goOn)
	if r := <-read; r.missed != "before the write" {
		t.Errorf("the reading under way gave %q", r.missed)
	}
	<-forgotten
	after := k.get(func(GuideReading) GuideReading { return GuideReading{missed: "after the write"} })
	if after.missed != "after the write" {
		t.Errorf("after the forget: %q, want it read anew", after.missed)
	}
}
