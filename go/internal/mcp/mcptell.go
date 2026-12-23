// The MCP tool tell (Telling someone about a page in
// docs/spec/navigation.md): the user tells others about a page, on TellPage
// in tell.go.

package mcp

import (
	"strconv"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
)

// tellTool: the MCP tool tell: the user tells others about a page. A tool
// that writes, though nothing of the wiki (toolWritesOwn): a connection
// that only reads tells nobody either.
func (tl *Tools) tellTool(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	if !tl.wk.Shared.MayWatch(user) {
		return "", ToolErr("Only a user of the wiki tells others about a page, and this asks for no user: nobody was told.")
	}
	raw, err := strArg(args, "slug", true)
	if err != nil {
		return "", err
	}
	names, err := listArg(args, "to", "to must be a list of user names", splitComma)
	if err != nil {
		return "", err
	}
	groups, err := listArg(args, "groups", "groups must be a list of group names", splitComma)
	if err != nil {
		return "", err
	}
	note, err := strArg(args, "note", false)
	if err != nil {
		return "", err
	}
	slug, err := tl.mcpPageSlug(strings.TrimSpace(raw), user)
	if err != nil {
		return "", err
	}
	if slug == "" {
		return "", tl.orPageNow(ToolErr("No page "+strconv.Quote(raw)+". Use list_pages to find its slug."), raw, user)
	}
	told, untold, err := tl.wk.News.TellPage(user, slug, names, groups, note)
	if err != nil {
		return "", ToolErr(err.Error())
	}
	cant := ""
	if len(untold) > 0 {
		cant = "Couldn't tell " + strings.Join(untold, ", ") + ": their watch file can't be read."
	}
	if len(told) == 0 {
		return "", ToolErr(cant)
	}
	return strings.TrimSpace("Told " + strings.Join(told, ", ") + " that the user wants them to see " + base + mdtext.PathURL("page", slug) +
		": on their Updates, and by mail for who turned that on. Nothing was written into the page. " + cant), nil
}
