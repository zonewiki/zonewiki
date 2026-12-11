package tasksyntax

import (
	"testing"
	"zonewiki/internal/taskmodel"
)

func TestRenameTagInText(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, want string }{
		{"[[tasks: list=shop keep=1]]", "[[tasks: list=shop keep=1]]"}, // a list is no tag (RenameListInText)
		{"[[tasks: tag=work,-shop]]", "[[tasks: tag=work,-food]]"},
		{"[[tasks: tag=#shop|home new=shop,x]]", "[[tasks: tag=#food|home new=food,x]]"},
		{"[[tasks: list=shopping tag=workshop labels=shop,b]]", "[[tasks: list=shopping tag=workshop labels=shop,b]]"},
		{"[go](/tasks?list=shop)", "[go](/tasks?list=shop)"},
		{"[go](/tasks?view=open&tag=shop#x)", "[go](/tasks?view=open&tag=food#x)"},
		{"http://wiki.lan/tasks?list=shop and /tasks?tag=a%7Cshop", "http://wiki.lan/tasks?list=shop and /tasks?tag=a%7Cfood"},
		{"[go](/tasks?list=other&view=shop)", "[go](/tasks?list=other&view=shop)"},
		{"/mytasks?list=shop", "/mytasks?list=shop"},
		{"#shop and shop stay, [[shop]] too", "#shop and shop stay, [[shop]] too"},
		{"`[[tasks: list=shop]]` and `/tasks?list=shop`", "`[[tasks: list=shop]]` and `/tasks?list=shop`"},
		{"```\n[[tasks: list=shop]]\n```\n", "```\n[[tasks: list=shop]]\n```\n"},
	} {
		if got := RenameTagInText(c.in, "shop", "food"); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
	if got := RenameTagInText("[[tasks: list=shop tag=shop]]", "shop", "Food"); got != "[[tasks: list=shop tag=Food]]" {
		t.Errorf("a tag keeps its spelling, a list of that name its name: %q", got)
	}
}

// A list's rename in text: the embeds and /tasks links that name it, by
// what the renamer says an address becomes; code and everything else stay.
// Here the main space's shop becomes food.
func TestRenameListInText(t *testing.T) {
	t.Parallel()
	keep := func(ref string, home taskmodel.Owner) string {
		if ListRefIn(ref, home) != "shop" {
			return ref
		}
		a := ParseListAddress(ref)
		a.Name = "food"
		return a.String()
	}
	for _, c := range []struct{ in, want string }{
		{"[[tasks: list=shop keep=1]]", "[[tasks: list=food keep=1]]"},
		{"[[tasks:  LIST=Shop   view=open]]", "[[tasks:  LIST=food   view=open]]"},
		{"[[tasks: list=main/shop]]", "[[tasks: list=main/food]]"},
		{"[[tasks: list=dev/shop]]", "[[tasks: list=dev/shop]]"},
		{"[[tasks: tag=shop new=shop]]", "[[tasks: tag=shop new=shop]]"},
		{"[[tasks: list=shopping labels=shop,b]]", "[[tasks: list=shopping labels=shop,b]]"},
		{"[go](/tasks?list=shop)", "[go](/tasks?list=food)"},
		{"http://wiki.lan/tasks?view=open&list=shop#x and /tasks?tag=shop", "http://wiki.lan/tasks?view=open&list=food#x and /tasks?tag=shop"},
		{"[go](/tasks?list=main%2Fshop)", "[go](/tasks?list=main/food)"},
		{"[go](/tasks?list=dev/shop)", "[go](/tasks?list=dev/shop)"},
		{"/mytasks?list=shop", "/mytasks?list=shop"},
		{"#shop and shop stay, [[shop]] too", "#shop and shop stay, [[shop]] too"},
		{"`[[tasks: list=shop]]` and `/tasks?list=shop`", "`[[tasks: list=shop]]` and `/tasks?list=shop`"},
		{"```\n[[tasks: list=shop]]\n```\n", "```\n[[tasks: list=shop]]\n```\n"},
	} {
		if got := RenameListInText(c.in, taskmodel.SharedOwner, keep); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
	// On a page of the space dev an embed's plain name is dev's list, a
	// link's the main space's, as the Tasks page reads it.
	for _, c := range []struct{ in, want string }{
		{"[[tasks: list=shop]]", "[[tasks: list=shop]]"},
		{"[[tasks: list=main/shop]]", "[[tasks: list=main/food]]"},
		{"[go](/tasks?list=shop)", "[go](/tasks?list=food)"},
	} {
		if got := RenameListInText(c.in, taskmodel.SpaceOwner("dev"), keep); got != c.want {
			t.Errorf("on dev's page %q: got %q, want %q", c.in, got, c.want)
		}
	}
}
