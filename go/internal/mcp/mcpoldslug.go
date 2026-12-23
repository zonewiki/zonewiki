// Slugs from before the wiki's format (garden/beds for main/garden/beds),
// which an assistant's notes and the pages' text still hold: a tool that
// reads follows one and says the address now, a tool that writes is refused
// with it. Only where the tool's own lookup found nothing, and only for who
// sees the page (Pages.PageMovedTo, Pages.FolderMovedTo): everyone else's
// answer is the one without the table, word for word.

package mcp

import (
	"errors"
	"maps"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
)

// pageNow: the slug now of the page raw names by its old address; "" where
// it is none user may be told of, where a page has the name now
// (mcpPageSlug), and where whether one has couldn't be told.
func (tl *Tools) pageNow(raw string, user asker.Asker) string {
	typed := typedSlug(raw)
	for _, old := range []string{typed, place.Slug(typed)} {
		to, ok := tl.wk.Pages.PageMovedTo(&shared.Req{User: user}, old)
		if !ok {
			continue
		}
		if slug, err := tl.mcpPageSlug(raw, user); slug != "" || err != nil {
			return ""
		}
		return to
	}
	return ""
}

// folderNow: pageNow for a folder: its name now, "" too where user finds a
// page in a folder of the name now.
func (tl *Tools) folderNow(folder string, user asker.Asker) string {
	if folder == "" {
		return "" // the whole wiki, as under has it
	}
	to, ok := tl.wk.Pages.FolderMovedTo(&shared.Req{User: user}, folder)
	if !ok {
		return ""
	}
	if some, err := tl.anyPage(user, folder, func(slug string) bool { return shared.InFolder(slug, folder) }); some || err != nil {
		return ""
	}
	return to
}

// changesNow: folderNow for history, which found no change under folder: ""
// too where the folder has changes user sees, which only the call's filters
// left out, and where that couldn't be told.
func (tl *Tools) changesNow(folder string, user asker.Asker) string {
	to := tl.folderNow(folder, user)
	if to == "" {
		return ""
	}
	own, err := tl.wk.Content.WikiChanges(user, wiki.ChangesOf{Under: folder}, 1)
	if err != nil {
		oplog.Logf("whether %s has a history: %v", folder, err)
		return ""
	}
	if len(own) > 0 {
		return ""
	}
	return to
}

// nowAt: what an answer says of the old address raw, whose page, or folder
// (a slash after it), is at to now.
func nowAt(raw, to string) string {
	what := "page"
	if strings.HasSuffix(to, "/") {
		what = "folder"
	}
	return strconv.Quote(strings.TrimSpace(raw)) + " is an old address: the " + what + " is " + to + " now. Use that from now on."
}

// orPageNow: err, a write tool's refusal of raw, or in its place the one
// that names the page's address now, where raw is an old one.
func (tl *Tools) orPageNow(err error, raw string, user asker.Asker) error {
	if te := (*toolError)(nil); !errors.As(err, &te) {
		return err
	}
	if to := tl.pageNow(raw, user); to != "" {
		return ToolErr("Nothing was done: " + nowAt(raw, to))
	}
	return err
}

// orFolderNow: orPageNow for a tool that takes a folder too: with a slash
// after it raw is one, without only where it is no page's old address.
func (tl *Tools) orFolderNow(err error, raw string, user asker.Asker) error {
	if te := (*toolError)(nil); !errors.As(err, &te) {
		return err
	}
	if !strings.HasSuffix(strings.TrimSpace(raw), "/") && tl.pageNow(raw, user) != "" {
		return err
	}
	if to := tl.folderNow(pagefiles.CleanFolder(raw), user); to != "" {
		return ToolErr("Nothing was done: " + nowAt(raw, to+"/"))
	}
	return err
}

// readsUnder: the tool run, which only reads, with an old address in its
// argument under followed.
func readsUnder(run func(*Tools, jsonobj.Obj, string, asker.Asker) (string, error)) func(*Tools, jsonobj.Obj, string, asker.Asker) (string, error) {
	return func(tl *Tools, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
		under, err := underArg(args)
		if err != nil {
			return run(tl, args, base, user) // refused in the tool's own order
		}
		to := tl.folderNow(under, user)
		if to == "" {
			return run(tl, args, base, user)
		}
		args = maps.Clone(args)
		args["under"] = []byte(jsonobj.Text(to))
		text, err := run(tl, args, base, user)
		if err != nil {
			return "", err
		}
		return nowAt(under, to+"/") + "\n" + text, nil
	}
}

// guidesNow: the page or folder raw (folder without its slashes) that
// read_guides is asked for, followed where the name is none of user's
// places: elsewhere the guides are those of a page not yet written there.
// said: the line that says so, "" where nothing was followed.
func (tl *Tools) guidesNow(raw, folder string, user asker.Asker) (newRaw, newFolder, said string) {
	if folder == "" {
		return raw, folder, ""
	}
	if named := tl.wk.Access.FolderNameFor(user, folder); named == access.NameKept || named == access.NameUnjudged {
		return raw, folder, ""
	}
	if to := tl.folderNow(folder, user); to != "" {
		return to + "/", to, nowAt(raw, to+"/") + "\n"
	}
	if to := tl.pageNow(raw, user); to != "" && !strings.HasSuffix(raw, "/") {
		return to, to, nowAt(raw, to) + "\n"
	}
	return raw, folder, ""
}
