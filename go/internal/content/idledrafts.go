// The drafts nobody finishes, saved as a version in their writer's name
// once they sit idle (docs/spec/editor.md, Saved after 10 minutes): which
// are due (IdleDrafts) and the save of one (CommitIdleDraft), which the
// wiki's idle saves' loop calls under the page lock, one rel at a time.

package content

import (
	"strings"
	"time"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasksyntax"
)

// How long a draft sits after its last write before it is saved: a page's
// typing, and a draft that is only checkboxes ticked (DraftOnlyTicks).
const (
	idleDraftAfter = 10 * time.Minute
	idleTicksAfter = 2 * time.Minute
)

// IdleDrafts: the drafts that may be due for an idle save at now (their
// rels, sorted), read without the page lock: a page's, with a writer and
// left at least idleTicksAfter ago. CommitIdleDraft decides each again
// under the lock. An error where the drafts can't be read.
func (cn *Content) IdleDrafts(now time.Time) ([]string, error) {
	ds, err := cn.Drafts()
	if err != nil {
		return nil, err
	}
	var due []string
	for _, rel := range tasksyntax.SortedKeys(ds) {
		if idleFor(ds[rel], now) >= idleTicksAfter && strings.HasSuffix(rel, ".md") {
			due = append(due, rel)
		}
	}
	return due, nil
}

// idleFor: how long d has sat at now since its last write; 0 for a
// draft without a writer (a hand edit, Zonewiki's own) or a time (a
// writer known, since when not), which no idle save takes.
func idleFor(d storage.Unversioned, now time.Time) time.Duration {
	if d.Writer == "" || d.Since.IsZero() {
		return 0
	}
	return now.Sub(d.Since)
}

// CommitIdleDraft saves the draft of the page at rel as a version in its
// writer's name ("Save <slug>", as the exit's CommitDrafts), when it has
// sat idle at now: idleDraftAfter since its last write, or idleTicksAfter
// where it differs from the version by ticks alone. Read again under the
// lock, so a save that came meanwhile (its time moved) keeps it a draft.
// Nothing for a draft without a writer (a hand edit is never committed
// by it), for what isn't a page (a task file waits for its catch-up, an
// upload for the exit), and for a text typed back to its version (git's
// note forgotten). A failure is logged and returned; the text and its
// writer stay, for the next look.
func (cn *Content) CommitIdleDraft(ph shared.PagesHeld, rel string, now time.Time) error {
	if err := cn.CheckHeld(ph, "CommitIdleDraft"); err != nil {
		return err
	}
	d, err := cn.Draft(rel)
	if err == nil {
		err = cn.commitIfIdle(ph, d, now)
	}
	if err != nil {
		oplog.Logf("the draft of %s, idle, couldn't be saved as a version: %v", rel, err)
	}
	return err
}

// commitIfIdle: CommitIdleDraft's decision and commit of the draft d.
func (cn *Content) commitIfIdle(ph shared.PagesHeld, d storage.Unversioned, now time.Time) error {
	idle := idleFor(d, now)
	slug, page := strings.CutSuffix(d.Rel, ".md")
	if idle < idleTicksAfter || !page || !cn.PageNamed(slug) {
		return nil
	}
	if idle < idleDraftAfter {
		ticks, err := cn.DraftOnlyTicks(d.Rel)
		if err != nil || !ticks {
			return err
		}
	}
	return cn.commitDraft(ph, d.Writer, d.Rel)
}
