package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki/wikitest"
)

// An asker who is no user (no name: no connection reaches a tool so, but
// a call may) watches nothing and tells nobody, and is told that only a
// user does: not that the wiki has no users.
func TestOnlyAUserWatchesOrTells(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/p": "# P\n"})
	args := jsonobj.Obj{"slug": []byte(`"p"`)}
	_, watchErr := toolsFor(wk).watchPageTool(args, "", asker.Asker{})
	_, tellErr := toolsFor(wk).tellTool(args, "", asker.Asker{})
	for tool, err := range map[string]error{"watch_page": watchErr, "tell": tellErr} {
		if err == nil || !strings.HasPrefix(err.Error(), "Only a user of the wiki") || strings.Contains(err.Error(), "no users") {
			t.Errorf("%s for no user: %v", tool, err)
		}
	}
}
