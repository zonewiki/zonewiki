// The MCP tool watch_page (Watching pages in docs/spec/navigation.md): a
// page or a folder watched, or no longer, on the watches watchfile.go keeps,
// and a task list followed (listfollow.go).

package mcp

import (
	"strconv"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/news"
	"zonewiki/internal/refusal"
	"zonewiki/internal/tasksyntax"
)

// followListTool: watch_page with '#name': the user follows the task list
// (FollowListOp), or no longer.
func (tl *Tools) followListTool(user asker.Asker, ref string, on bool) (string, error) {
	l, err := tl.wk.Tasks.FollowListOp(user, tasksyntax.CleanList(ref), on)
	if _, refused := refusal.RefusalOf(err); err != nil && !refused {
		return "", err // lists that can't be read: said as every tool says it
	} else if refused {
		return "", ToolErr(err.Error() + ". search_tasks lists the lists by their names.")
	}
	if !on {
		return "The user no longer follows the task list " + l.Ref + ".", nil
	}
	return "The user follows the task list " + l.Ref + " now: what someone else does on any task in it, and a task someone adds to it, is news to them (search_tasks with updated).", nil
}

// noWatchMsg: what a tool answers an asker who is no user (MayWatch).
const noWatchMsg = "Only a user of the wiki watches pages, and this asks for no user: nothing is watched."

// watchPageTool: the MCP tool watch_page: the user watches a page, or a
// folder (with a slash after it), or with watch false no longer. A tool
// that writes, though nothing of the wiki: a connection that only reads
// doesn't change what its user watches either.
func (tl *Tools) watchPageTool(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	if !tl.wk.Shared.MayWatch(user) {
		return "", ToolErr(noWatchMsg)
	}
	raw, err := strArg(args, "slug", true)
	if err != nil {
		return "", err
	}
	on := true
	if !args.Null("watch") {
		if on, err = boolArg(args, "watch"); err != nil {
			return "", err
		}
	}
	raw = strings.TrimSpace(raw)
	if list, isList := strings.CutPrefix(raw, "#"); isList {
		return tl.followListTool(user, list, on)
	}
	key, keyOf := "", tl.wk.News.WatchKey
	if !on {
		keyOf = tl.wk.News.UnwatchKey
	}
	if strings.HasSuffix(raw, "/") {
		key = keyOf(user, "", raw)
	} else if slug, err := tl.mcpPageSlug(raw, user); err != nil {
		return "", err
	} else if slug != "" {
		key = keyOf(user, slug, "")
	}
	if key == "" {
		return "", ToolErr("No page " + strconv.Quote(raw) + ". Use list_pages to find its slug; a folder takes a slash after it.")
	}
	if err := tl.wk.News.SetWatch(user, key, on); err != nil {
		return "", err
	}
	what := "the page " + key
	if strings.HasSuffix(key, "/") {
		what = "the folder " + key + " (every page in it, those made later too)"
	}
	if !on {
		return "The user no longer watches " + what + ".", nil
	}
	return "The user watches " + what + " now: a change someone else makes there is news to them, in " + base + news.WatchedHref +
		" and in history with watched.", nil
}
