// What a write's answer says where strangers read a page it wrote, by a
// share link (Pages.ShareSaidTo): put into every tool that writes pages by
// the table of the tools (sayingShown), so none can forget it.

package mcp

import (
	"errors"
	"slices"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
)

// sayingShown: table, each of its tools that writes pages ending its answer
// with shownSaid of the pages it put in place.
func sayingShown(table map[string]mcpTool) map[string]mcpTool {
	for name, tool := range table {
		if write := tool.Write; write != nil {
			tool.Write = func(tl *Tools, ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
				text, err := write(tl, ph, args, base, user)
				return tl.withShown(ph, user, text, err)
			}
		}
		if look := tool.Look; look != nil {
			tool.Look = func(tl *Tools, args jsonobj.Obj, base string, user asker.Asker) (string, func(shared.PagesHeld, asker.Asker) (string, error), error) {
				answer, write, err := look(tl, args, base, user)
				if err != nil || write == nil {
					return answer, nil, err
				}
				return answer, func(ph shared.PagesHeld, user asker.Asker) (string, error) {
					text, err := write(ph, user)
					return tl.withShown(ph, user, text, err)
				}, nil
			}
		}
		table[name] = tool
	}
	return table
}

// withShown: a tool's answer (text, err) with shownSaid of the pages put
// under ph: at the text's end, or beside an error that left them in place
// (ShownOf).
func (tl *Tools) withShown(ph shared.PagesHeld, user asker.Asker, text string, err error) (string, error) {
	said := tl.shownSaid(ph.PagesPut(), user, true)
	switch {
	case said == "":
		return text, err
	case err != nil:
		return text, &shownError{err, said}
	}
	return text + said, nil
}

// shownError: err, which left pages in place that strangers read (said:
// shownSaid).
type shownError struct {
	error
	said string
}

func (e *shownError) Unwrap() error { return e.error }

// ShownOf: a tool's error without what it says of strangers, and that (""
// for nothing), for the door to put after its own words (WithShownSaid).
func ShownOf(err error) (without error, said string) {
	if e := (*shownError)(nil); errors.As(err, &e) {
		return e.error, e.said
	}
	return err, ""
}

// WithShownSaid: err, a tool's as the door words it, with said (ShownOf's)
// after its words, whichever kind it is; as it is where said is "". One with
// no words for an assistant is logged, and answered that a part is written:
// said is only there where one is.
func WithShownSaid(err error, said string) error {
	if err == nil || said == "" {
		return err
	}
	if te := (*toolError)(nil); errors.As(err, &te) {
		return ToolErr(te.msg + said)
	}
	oplog.Logf("a tool failed with pages written: %v", err)
	return ToolErr("This failed after something was written (Zonewiki's log says why). Look at what is there before you call again." + said)
}

// shownNamed: this many of the pages strangers read are named.
const shownNamed = 10

// shownSaid: the line of an answer that says strangers read the pages slugs,
// just written, as user may be told of it; "" where none of them is shown.
// Of several pages it names those shown, of one alone it needn't. A page user
// can't see is left out before any is counted: the line's form would tell of
// it. Asked after the write, as its text may have hidden the page or shown
// it; written false: before one, of which the line then says nothing.
func (tl *Tools) shownSaid(slugs []string, user asker.Asker, written bool) string {
	if !tl.wk.Store.Cfg.ShareLinks {
		return ""
	}
	slugs = slices.DeleteFunc(slices.Clone(slugs), func(slug string) bool { return !tl.wk.Access.CanSee(user, slug) })
	var shown []string
	what, more := "this page", ""
	if len(slugs) > 1 {
		what = "all of these pages"
	}
	for _, slug := range slugs {
		said, err := tl.wk.Pages.ShareSaidTo(user, slug)
		if err != nil {
			oplog.Logf("whether a share link shows %s, written by a tool, can't be told (where .zone/share-links is damaged, taking it away ends every link and mends that): %v", slug, err)
			untold := "\nIt can't"
			if written {
				untold = "\nWhat was written stands, but it can't"
			}
			return untold + " be told now whether strangers with a link read " + what + "."
		}
		if said == nil {
			continue
		}
		if len(shown) == shownNamed {
			more = " and more"
			break
		}
		shown = append(shown, slug)
	}
	switch {
	case len(shown) == 0:
		return ""
	case len(slugs) == 1:
		return "\nStrangers with a link read this page."
	}
	return "\nStrangers with a link read " + strings.Join(shown, ", ") + more + "."
}

// uploadShown: shownSaid of the page upload_file's file is for, "" for none
// or a task: the file shows there once linked. An upload is no page put in
// place (PagesPut), so this alone says it. stored false: a ticket's answer.
func (tl *Tools) uploadShown(page string, isTask, stored bool, user asker.Asker) string {
	slug := strings.Trim(page, "/")
	if slug == "" || isTask || !tl.wk.Store.Cfg.ShareLinks {
		return ""
	}
	if there, err := tl.mcpPageSlug(page, user); err == nil && there != "" {
		slug = there
	}
	return tl.shownSaid([]string{slug}, user, stored)
}
