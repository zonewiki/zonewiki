package mcp

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// wrongTypeArgs: kv as storeReadsArgs has it, with name as the JSON raw.
func wrongTypeArgs(name, raw string, kv ...string) jsonobj.Obj {
	args := storeReadsArgs(kv...)
	args[name] = json.RawMessage(raw)
	return args
}

// An argument that says how a write is made (what to merge with, whether
// to replace, where the text is from) and is of another type than its
// definition's is refused by its name with nothing written, never taken as
// not given: a base_hash that is a number would else replace the page
// without the merge. Given as null it is as not given.
func TestAWritesArgumentOfAnotherTypeWritesNothing(t *testing.T) {
	const page = "# P\n\nthe user's new line\n"
	type write = func(*Tools, shared.PagesHeld, jsonobj.Obj, string, asker.Asker) (string, error)
	over := wrongTypeArgs("overwrite", "true", "slug", "main/p", "content", "# P\n\nassistant\n")
	with := func(args jsonobj.Obj, name string) jsonobj.Obj {
		args = jsonobj.Obj{"slug": args["slug"], "content": args["content"], "overwrite": args["overwrite"]}
		args[name] = nil
		return args
	}
	for _, c := range []struct {
		what, arg string
		raws      []string
		write     write
		args      jsonobj.Obj
	}{
		{"write_page", "base_hash", []string{`1234567890123456`, `["x"]`, `false`, `{}`}, (*Tools).writePage, with(over, "base_hash")},
		{"write_page", "source", []string{`7`, `["a mail"]`}, (*Tools).writePage, with(over, "source")},
		{"write_page", "overwrite", []string{`"true"`, `1`}, (*Tools).writePage, storeReadsArgs("slug", "main/new", "content", "# N\n")},
		{"write_page, a note", "overwrite", []string{`"true"`}, (*Tools).writePage, wrongTypeArgs("note", "true", "slug", "n", "content", "# N\n")},
		{"edit_page", "replace_all", []string{`"true"`, `1`}, (*Tools).editPageTool, storeReadsArgs("slug", "main/p", "old_string", "new", "new_string", "old")},
		{"edit_page", "source", []string{`7`}, (*Tools).editPageTool, storeReadsArgs("slug", "main/p", "old_string", "new", "new_string", "old")},
		{"upload_file", "source", []string{`7`}, (*Tools).uploadFileTool, storeReadsArgs("filename", "a.txt", "text", "x", "page", "main/p")},
	} {
		for _, raw := range append(c.raws, "null") {
			wk := wikitest.New(t, map[string]string{"main/p": page})
			wikitest.WithUsers(t, wk, "alice")
			tl, alice := toolsFor(wk), access.AsUser("alice")
			listed := func() (slugs []string) {
				for _, p := range wk.Access.VisiblePages(alice) {
					slugs = append(slugs, p.Slug)
				}
				return slugs
			}
			before := listed()
			c.args[c.arg] = json.RawMessage(raw)
			got, err := writeHeld(tl, c.write, c.args, "", alice)
			if raw == "null" {
				if err != nil {
					t.Errorf("%s, %s null: %v; want it as not given", c.what, c.arg, err)
				}
				continue
			}
			var told *toolError
			if !errors.As(err, &told) || !strings.HasPrefix(err.Error(), c.arg+" must be ") {
				t.Errorf("%s, %s %s: %q, %v; want it refused by its name", c.what, c.arg, raw, got, err)
			}
			if text, err := tl.pageText("main/p"); err != nil || text != page || !slices.Equal(listed(), before) {
				t.Errorf("%s, %s %s wrote: %q, %v, pages %q", c.what, c.arg, raw, text, err, listed())
			}
		}
	}
}

// An edit that names something else, or lacks one of its two texts, is
// refused by the name, and by its number among edits, with nothing written:
// a new_string misspelled or null would else delete the text. Only an empty
// one deletes; a null or a client's own name ("_") is passed over, as an
// argument's is.
func TestAnEditThatIsntWholeDeletesNothing(t *testing.T) {
	const page = "# P\n\none two\n"
	first := `{"old_string":"two","new_string":"2"},`
	for _, c := range []struct{ arg, raw, want string }{
		{"edits", `[` + first + `{"old_string":"one","newString":"1"}]`, "Edit 2: an edit has no newString"},
		{"edits", `[` + first + `{"old_string":"one","new_string":"1","replaceAll":true}]`, "Edit 2: an edit has no replaceAll"},
		{"edits", `[` + first + `{"old_string":"one"}]`, "Edit 2: new_string is missing"},
		{"edits", `[` + first + `{"old_string":"one","new_string":null}]`, "Edit 2: new_string is missing"},
		{"edits", `[` + first + `{"old_string":"one","new_string":1}]`, "Edit 2: new_string must be a string"},
		{"edits", `[` + first + `{"new_string":"1"}]`, "Edit 2: old_string must be a non-empty string"},
		{"edits", `[` + first + `{"old_string":null,"new_string":"1"}]`, "Edit 2: old_string must be a non-empty string"},
		{"edits", `[` + first + `{"old_string":1,"new_string":"1"}]`, "Edit 2: old_string must be a string"},
		{"edits", `[` + first + `{"old_string":"one","new_string":"1","replace_all":"true"}]`, "Edit 2: replace_all must be true or false"},
		{"old_string", `"one"`, "new_string is missing"},
		{"edits", `[` + first + `{"old_string":"one ","new_string":"","replace_all":null,"note":null,"_id":7}]`, ""},
	} {
		wk := wikitest.New(t, map[string]string{"main/p": page})
		tl := toolsFor(wk)
		got, err := writeHeld(tl, (*Tools).editPageTool, wrongTypeArgs(c.arg, c.raw, "slug", "main/p"), "", access.AsUser(""))
		text, _ := tl.pageText("main/p")
		if c.want == "" {
			if err != nil || text != "# P\n\n2\n" {
				t.Errorf("%s: %q, %v, the page %q; want it done", c.raw, got, err, text)
			}
			continue
		}
		var told *toolError
		if !errors.As(err, &told) || !strings.HasPrefix(err.Error(), c.want) || text != page {
			t.Errorf("%s: %q, %v, the page %q; want %q and nothing written", c.raw, got, err, text, c.want)
		}
	}
}
