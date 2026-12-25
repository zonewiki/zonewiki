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
