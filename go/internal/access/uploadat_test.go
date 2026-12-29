package access

import (
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// An address of an upload names its place as PlaceAt finds it, exactly
// as spelled; one that is no place's is not ok and its place no one's,
// never the main space's: a user there isn't, "~Alice", a private space
// she doesn't have, "Main", a made space's subfolder, spaces/main.
func TestAnUploadsAddressNamesItsPlaceOrNone(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	alice := place.Place{Kind: place.OfUser, Name: "alice"}
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	dev := place.Place{Kind: place.OfSpace, Name: "dev"}
	for addr, want := range map[string]place.Place{
		"/uploads/main/a.png":                            place.Everyone(),
		"/_assets/a.png":                                 place.Everyone(),
		"/uploads/_tasks/0123abcd@dev/a.png":             place.PlaceOfTask("0123abcd", taskmodel.SpaceOwner("dev")),
		"/uploads/_tasks/0123abcd@main/a.png":            place.PlaceOfTask("0123abcd", taskmodel.SharedOwner()),
		"/uploads/_tasks/0123abcd@~/alice/home/a.png":    place.PlaceOfTask("0123abcd", taskmodel.UserOwner("alice")),
		"/uploads/_tasks/0123abcd@~/alice/journal/a.png": place.PlaceOfTask("0123abcd", taskmodel.PrivateSpaceOwner("alice", "journal")),
		"/uploads/~alice/a.png":                          alice,
		"/spaces/~alice/_assets/a.png":                   alice,
		"/uploads/~alice/journal/a.png":                  journal,
		"/spaces/~alice/journal/_assets/a.png":           journal,
		"/uploads/dev/a.png":                             dev,
		"/spaces/dev/_assets/a.png":                      dev,
	} {
		if got, file, ok := ac.UploadAt(addr); !ok || got != want || file != "a.png" {
			t.Errorf("%s: %+v %q %v, want %+v", addr, got, file, ok, want)
		}
	}
	for _, addr := range []string{
		"/uploads/~ghost/a.png", "/uploads/~Alice/a.png", "/uploads/~alice/trips/a.png", "/uploads/~/a.png",
		"/uploads/Main/a.png", "/uploads/MAIN/a.png", "/uploads/~dev/a.png", "/uploads/x_y/a.png", "/uploads/Dev/a.png",
		"/spaces/main/_assets/a.png", "/uploads/~alice/_assets/a.png", "/uploads/dev/x/a.png", "/uploads/main/x/a.png",
		"/uploads/_tasks/0123abcd/a.png", "/_tasks/files/0123abcd/_assets/a.png", // a task's by its id: no place before it is asked for whom
		"/uploads/_tasks/0123abcd@/a.png", "/uploads/_tasks/0123abcd@Dev/a.png", "/uploads/_tasks/0123abcd@~/alice/a.png",
		"/uploads/_tasks/0123abcd@~alice/a.png", "/uploads/_tasks/0123abcd@dev/x/a.png",
		"/spaces/~alice/trips/_assets/a.png", "/uploads/~bob/../~alice/a.png", "/nothing",
	} {
		if got, file, ok := ac.UploadAt(addr); ok || got != (place.Place{}) || file != "" {
			t.Errorf("%s: %+v %q %v, want no place", addr, got, file, ok)
		}
	}
}
