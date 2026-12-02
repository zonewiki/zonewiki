package mcp

import (
	"encoding/json"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// An asker that only reads (an assistant's read-only connection) sees what
// its user sees and changes nothing: the permission model says so itself,
// whichever door asks.
func TestAReadOnlyAskerChangesNothing(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"plans": "# Plans\n", "private/alice/diary": "# Diary\n", "private/bob/own": "# Own\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	alice, reading := wiki.AsUser("alice"), asker.Asker{Name: "alice", ReadOnly: true}
	for _, slug := range []string{"plans", "private/alice/diary"} {
		if !wk.CanSee(reading, slug) || !wk.CanWrite(alice, slug) {
			t.Errorf("%s: alice writes it, and reading she sees it", slug)
		}
		if wk.CanWrite(reading, slug) || !wk.ReadOnly(reading, slug) {
			t.Errorf("%s: written by an asker that only reads", slug)
		}
		if why := wk.ReadOnlyWhy(reading, slug).String(); why != wiki.MsgReadOnlyConnection.With().String() {
			t.Errorf("%s: told %q", slug, why)
		}
	}
	if wk.CanSee(reading, "private/bob/own") {
		t.Error("reading, alice sees bob's page")
	}
	if wk.MayWriteTasks(alice) != nil {
		t.Error("alice may not write tasks")
	}
	if rf, ok := wiki.RefusalOf(wk.MayWriteTasks(reading)); !ok || rf.Kind != wiki.RefusedReadOnly || rf.Text() != wiki.MsgReadOnlyConnection.With().String() {
		t.Errorf("tasks for an asker that only reads: %v", wk.MayWriteTasks(reading))
	}
	if !wk.ChangesNothing(reading) || wk.ChangesNothing(alice) {
		t.Error("ChangesNothing")
	}
	// The operations refuse, not only the doors.
	if err := wk.CreatePageOp(reading, "new", "# New\n", ""); err == nil {
		t.Error("a page made by an asker that only reads")
	}
	if _, _, _, err := wk.ChangePageOp(reading, "plans", "Update", "", func(string) (string, error) { return "# Changed\n", nil }); err == nil {
		t.Error("a page changed by an asker that only reads")
	}
	if _, err := wk.CreateTask(reading, jsonobj.Obj{"title": json.RawMessage(`"x"`)}, "Create task"); err == nil {
		t.Error("a task made by an asker that only reads")
	}
	if _, err := wk.ReorderTasks(reading, nil, wiki.OrderPos{At: "top"}, "Reorder tasks"); !wikitest.RefusedWith(err, wiki.RefusedReadOnly) {
		t.Errorf("tasks moved in the manual order by an asker that only reads: %v", err)
	}
	for _, tool := range toolsFor(wk).toolList(reading) {
		if name := tool["name"].(string); writeTool(name) {
			t.Errorf("an asker that only reads is given %s", name)
		}
	}
}
