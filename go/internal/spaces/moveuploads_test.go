package spaces

// What a page that moves to another space takes along of the uploads it
// shows (docs/spec/spaces.md, What a move takes along): copies of the files of the
// space it leaves, each once, under names free in the space it enters,
// streamed; a move whose files can't go along refused before anything is
// written, through every door.

import (
	"testing"
)

// spacesPutFile writes data at rel in the wiki, its folders made.
func spacesPutFile(t *testing.T, wk *spacesTestWiki, rel string, data []byte) {
	t.Helper()
	spacesByHand(t, wk, rel, string(data))
}
