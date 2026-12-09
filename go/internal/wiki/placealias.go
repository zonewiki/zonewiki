// A place's types, package place's, under the wiki's names.

package wiki

import "zonewiki/internal/place"

// What a place is, its kinds and its folders are package place's, which
// reads no file and knows no asker; what the wiki asks of a place (who is
// in it, who sees and writes it, which place a path is) is here, in
// internal/access: place.go, membership.go and access.go.
type (
	// Place: whose a page, a file, a task or a list is (PlaceOf,
	// OwnerPlace, PlaceOfTask, Everyone).
	Place = place.Place
	// PlaceKind: whose a place is: no one's, everyone's, a user's, a
	// group's, a task's files' or the wiki's guide's.
	PlaceKind = place.PlaceKind
)
