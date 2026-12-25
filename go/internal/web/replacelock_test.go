package web

// replace_in_pages searches without the page writes' lock, which its door
// takes for the write alone (docs/spec/mcp.md, replace_in_pages).

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// replacelockWait: how long a call that should go through at once may take
// before it counts as waiting for the lock.
const replacelockWait = 20 * time.Second

// replacelockContext: a request's context that runs searching once, the
// first time it is asked for its end: as the search begins, which sets its
// time limit on it.
type replacelockContext struct {
	context.Context
	once      sync.Once
	searching func()
}

func (c *replacelockContext) Done() <-chan struct{} {
	c.once.Do(c.searching)
	return c.Context.Done()
}

// replacelockCall: alice's call of the tool name, args in JSON, through
// the door, its request ending with ctx.
func replacelockCall(ctx context.Context, wk *wiki.Wiki, name, args string) (string, error) {
	r := httptest.NewRequest("POST", "/mcp", nil)
	var obj jsonobj.Obj
	if err := json.Unmarshal([]byte(args), &obj); err != nil {
		return "", err
	}
	out, err := web(wk).callMCPTool(withUser(r.WithContext(ctx), "alice"), name, obj)
	if err != nil {
		return "", err
	}
	return out[0].Text, nil
}

// A dry run, and a replace that finds nothing to write, answer while
// another write holds the lock.
func TestAReplaceThatWritesNothingTakesNoLock(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nBUG-1\n"})
	wikitest.WithUsers(t, wk, "alice")
	for args, want := range map[string]string{
		`{"find": "BUG", "replace": "ISSUE"}`:                    "Dry run, nothing written: would replace 1 occurrence on 1 page",
		`{"find": "none", "replace": "ISSUE", "dry_run": false}`: `Nothing matches "none" outside code`,
	} {
		var got string
		var err error
		done := make(chan struct{})
		wk.Shared.WithPagesLocked(func(shared.PagesHeld) {
			go func() { got, err = replacelockCall(t.Context(), wk, "replace_in_pages", args); close(done) }()
			select {
			case <-done:
			case <-time.After(replacelockWait):
				t.Errorf("%s waited for the lock", args)
			}
		})
		<-done
		if err != nil || !strings.HasPrefix(got, want) {
			t.Errorf("%s: %q, %v; want %q", args, got, err, want)
		}
	}
}

// A save made while a replace searches goes through, and the replace,
// which writes after it, keeps what it changed.
func TestASaveGoesThroughWhileAReplaceSearches(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nBUG-1\n", "main/b": "# B\n\nBUG-2\n"})
	wikitest.WithUsers(t, wk, "alice")
	saved := make(chan error, 1)
	searched := false
	ctx := &replacelockContext{Context: t.Context(), searching: func() {
		searched = true
		done := make(chan struct{})
		go func() {
			_, err := replacelockCall(t.Context(), wk, "append_to_page", `{"slug": "main/a", "content": "Typed meanwhile, BUG-3."}`)
			saved <- err
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(replacelockWait):
			t.Error("the save waited for the search")
		}
	}}
	got, err := replacelockCall(ctx, wk, "replace_in_pages", `{"find": "BUG", "replace": "ISSUE", "dry_run": false}`)
	if err != nil || !strings.HasPrefix(got, "Replaced 3 occurrences on 2 pages outside code, in one commit: main/a, main/b") {
		t.Errorf("replace_in_pages: %q, %v", got, err)
	}
	if !searched {
		t.Fatal("the search never asked for its request's end")
	}
	if err := <-saved; err != nil {
		t.Errorf("the save: %v", err)
	}
	text, _, err := wk.Access.PageStore().Read(t.Context(), "main/a")
	if err != nil || !strings.Contains(text, "ISSUE-1") || !strings.Contains(text, "Typed meanwhile, ISSUE-3.") {
		t.Errorf("main/a holds %q, %v; want the save's text, replaced in", text, err)
	}
}
