package place_test

import (
	"testing"
	"zonewiki/internal/place"
)

// Every form an upload is served under, old and new, is read by the one
// parser, and nothing else is: a wrong number of segments, an empty, "."
// or ".." one, a backslash, more than a file after /uploads/main/, a made
// space's subfolder. The space is handed on as spelled, for PlaceAt.
func TestUploadsPathsAreReadByTheirShapeAlone(t *testing.T) {
	t.Parallel()
	type at = place.UploadAt
	for path, want := range map[string]at{
		"/uploads/main/a.png":                  {Main: true, File: "a.png"},
		"/uploads/_tasks/0123abcd/a.png":       {Task: "0123abcd", File: "a.png"},
		"/uploads/dev/a.png":                   {Space: "dev", File: "a.png"},
		"/uploads/~alice/a.png":                {Space: "~alice", File: "a.png"},
		"/uploads/~alice/journal/a.png":        {Space: "~alice/journal", File: "a.png"},
		"/uploads/~alice/journal":              {Space: "~alice", File: "journal"},
		"/uploads/Main/a.png":                  {Space: "Main", File: "a.png"}, // no place's (PlaceAt), never the main space
		"/uploads/a b.png/x.png":               {Space: "a b.png", File: "x.png"},
		"/_assets/a.png":                       {Main: true, File: "a.png"},
		"/spaces/dev/_assets/a.png":            {Space: "dev", File: "a.png"},
		"/spaces/~alice/_assets/a.png":         {Space: "~alice", File: "a.png"},
		"/spaces/~alice/journal/_assets/a.png": {Space: "~alice/journal", File: "a.png"},
		"/_tasks/files/0123abcd/_assets/a.png": {Task: "0123abcd", File: "a.png"},
		"/spaces/main/_assets/a.png":           {Space: "main", File: "a.png"}, // spaces/main: no one's (SpaceName)
		"/uploads/~alice/_assets/a.png":        {Space: "~alice/_assets", File: "a.png"},
	} {
		if got, ok := place.ParseUploadPath(path); !ok || got != want {
			t.Errorf("%q: %+v %v, want %+v", path, got, ok, want)
		}
	}
	for _, path := range []string{
		"/uploads/_tasks/../a.png",
		"/uploads/main/x/a.png",
		"/uploads/main",
		"/uploads/main/",
		"/uploads/a.png",
		"/uploads/_tasks/a.png",
		"/uploads/_tasks/1/2/a.png",
		"/uploads/dev/x/a.png",
		"/uploads/~alice/journal/x/a.png",
		"/uploads//a.png",
		"/uploads/./a.png",
		"/uploads/../_assets/a.png",
		"/uploads/dev/..",
		`/uploads/dev/a\b.png`,
		`/uploads/~bob\..\~alice/a.png`,
		"uploads/main/a.png",
		"/_assets/x/a.png",
		"/_assets/",
		"/spaces/dev/x/_assets/a.png",
		"/spaces/_assets/a.png",
		"/spaces/~alice/journal/x/_assets/a.png",
		"/_tasks/files/1/2/_assets/a.png",
		"/_tasks/files/1/a.png",
		"/private/alice/_assets/a.png",
		"/groups/dev/_assets/a.png",
		"/page/uploads/main/a.png",
		"",
		"/",
	} {
		if got, ok := place.ParseUploadPath(path); ok || got != (at{}) {
			t.Errorf("%q: %+v, want none", path, got)
		}
	}
}

// "main" is the main space's name in an address and so no made space's
// nor a private space's: the parser's /uploads/main/ can't be anyone's
// space of that name.
func TestMainIsNoSpacesName(t *testing.T) {
	t.Parallel()
	if place.SpaceName(place.MainSpaceName) || place.PrivateSpaceName(place.MainSpaceName) || place.SpaceName(place.TaskUploadsSpace) {
		t.Error("main or _tasks can be a space's name")
	}
}
