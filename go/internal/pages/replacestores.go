// A replace of pages over several spaces' stores: ReplacePagesOp, one
// landing per store after every store's checks (WritePagesOp writes each).
package pages

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// PageNewText: a page and the text it is to hold (ReplacePagesOp), and At,
// the stamp of the read that text was made from (PageWrite.At).
// Open to the doors as a type they fill.
//
//zone:door
type PageNewText struct {
	Slug, Text string
	At         storage.Stamp
}

// PagesReplaced: what ReplacePagesOp did: how many pages had text kept
// first (KeepPendingPages), and the spaces' stores it landed in, one commit each (its kept text's
// aside).
type PagesReplaced struct {
	Kept   int
	Stores int
}

// ReplacePagesOp writes each page's new text, one commit per store the
// pages lie in (the store's StoreOf: on git a store per
// space, on SQLite the one store), in the stores' keys' order, each with
// message, which names no page and no count, so that no store's commit
// tells of another's pages. Each landing is WritePagesOp's of its
// store's pages, each page resting on its At (a page changed since
// refuses, the assistant told to read it and call again). Before the
// first lands, every store's pages are checked under ph as each landing
// checks its own (replaceChecks): a refusal of any refuses the whole,
// none written. A landing refused after k stores landed leaves those
// landed and says so (replacedInPart): every page is whole either way.
// what names the pages in the note about text kept first
// (KeepPendingPages).
func (pg *Pages) ReplacePagesOp(ph shared.PagesHeld, user access.Asker, pages []PageNewText, message commitwords.Subject, what string) (r PagesReplaced, err error) {
	if err := pg.CheckHeld(ph, "ReplacePagesOp"); err != nil {
		return r, err
	}
	w := PagesWrite{Message: message, What: what, door: doorAssistant}
	for _, p := range pages {
		w.Pages = append(w.Pages, PageWrite{Slug: p.Slug, Text: p.Text, At: p.At})
	}
	keys, byStore, err := pg.replaceStores(w)
	if err != nil {
		return r, err
	}
	if len(keys) > 1 {
		if err := pg.replaceChecks(ph, user, w); err != nil {
			return r, err
		}
	}
	for k, key := range keys {
		kept, err := pg.WritePagesOp(ph, user, byStore[key])
		r.Kept += kept
		if err != nil {
			return r, replacedInPart(keys[:k], keys[k:], err)
		}
		r.Stores++
	}
	return r, nil
}

// replaceStores: w's pages as one write per store they lie in (StoreOf
// of each page's rel), each asked GuidePullsRefused already where there
// are several (replaceChecks), and the stores' keys in their order. A
// page in no store is refused before any lands.
func (pg *Pages) replaceStores(w PagesWrite) ([]storage.StoreKey, map[storage.StoreKey]PagesWrite, error) {
	byStore := make(map[storage.StoreKey]PagesWrite) // each w with its store's pages, its message ReplacePagesOp's
	for _, p := range w.Pages {
		key, _, ok := pg.StoreOf(p.Slug + ".md")
		if !ok {
			return nil, nil, refusal.RefuseAs(refusal.RefusedNotFound, msgNoPage, p.Slug)
		}
		g, seen := byStore[key]
		if !seen {
			g = w
			g.Pages = nil
		}
		g.Pages = append(g.Pages, p)
		byStore[key] = g
	}
	keys := slices.Sorted(maps.Keys(byStore))
	if len(keys) > 1 {
		for _, key := range keys {
			g := byStore[key]
			g.asked = true
			byStore[key] = g
		}
	}
	return keys, byStore, nil
}

// replaceChecks: what refuses w's write in any store, asked of all its
// pages at once under ph before the first store lands: each page
// user's to write and there (WritablePage), named once, as it was read
// (its stamp now At's: else changedRefusal), its text pulling in no
// page a guide's reader doesn't see (GuidePullsRefused, which the
// landings then don't ask again). Each landing still checks its own
// again (WritePagesOp): a page changed between is that landing's
// refusal, and git failing there (its pending pages, its commit) that
// landing's failure, said by replacedInPart.
func (pg *Pages) replaceChecks(ph shared.PagesHeld, user access.Asker, w PagesWrite) error {
	files := make([]shared.FileLand, len(w.Pages))
	paths := make([]string, len(w.Pages))
	over := map[string]*string{}
	for i, p := range w.Pages {
		f, err := pg.pageToWrite(user, p)
		if err != nil {
			return err
		}
		if slices.Contains(paths[:i], f.Path) {
			return refusal.Refuse(msgPageNamedTwice, p.Slug)
		}
		files[i], paths[i], over[f.Path] = f, f.Path, &w.Pages[i].Text
	}
	for i, p := range w.Pages {
		if at, err := pg.PageStamp(p.Slug); err != nil || at != files[i].At {
			return pg.changedRefusal(w.Pages, files, w.door)
		}
	}
	return pg.GuidePullsRefused(user, over)
}

// replacedInPart: ReplacePagesOp's answer where the landing of the store
// left[0] failed with err after the stores done landed: err itself
// where none did. A refusal (nothing written in left[0]) is refused
// again naming the spaces done and those not written, with its own
// words; any other failure is MadeInPart's, saying the same (and, where
// left[0]'s pages are written all the same, what err says of them: not
// committed, they are the asker's drafts, which the asker's next save of
// them commits; a call again finds nothing to replace in them).
func replacedInPart(done, left []storage.StoreKey, err error) error {
	if len(done) == 0 {
		return err
	}
	if re, ok := refusal.RefusalOf(err); ok {
		return refusal.RefuseSaid(re.Kind, msgPagesReplacedInPart.With(storeNames(done), storeNames(left), re.Text()))
	}
	msg := fmt.Sprintf("replaced in %s and committed there", storeNames(done))
	var we *pagefiles.WriteError
	if errors.As(err, &we) && we.Written() {
		msg += fmt.Sprintf("; in %s %s", left[0], we.Said())
		if errors.Is(err, storage.ErrNotCommitted) && !errors.Is(err, storage.ErrPutBack) && pagefiles.LandingLeftBy(err).NotCommitted {
			msg += ": those pages are kept as your drafts, committed under your name by the next save of them"
		}
		left = left[1:]
	}
	if len(left) > 0 {
		msg += fmt.Sprintf("; in %s nothing was written, and the same call again replaces there", storeNames(left))
	}
	return pagefiles.MadeInPart(msg, err)
}

// storeNames: the stores' keys (each a space's folder as written) as a
// list in words.
func storeNames(keys []storage.StoreKey) string {
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = string(k)
	}
	return strings.Join(names, ", ")
}
