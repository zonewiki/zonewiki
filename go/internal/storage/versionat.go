// A version and the store that made it, and its outward form (the router
// design's version form D): the store's own id, bare where a page names
// the store, followed by "@" and the store's key where nothing else does.

package storage

import "strings"

// VersionAt: a version (ID, as its store names it) and the store that
// made it; Store "" is the one store of a wiki kept whole (and a token
// that names none, ParseVersionAt). A store is only ever handed the ID.
type VersionAt struct {
	Store StoreKey
	ID    Version
}

// storeKeyMax: the longest store key a token may name.
const storeKeyMax = 255

// String: the outward form, whole: the ID, and where Store isn't "" an
// "@" and the key as written ("3f2a9c1@dev", "3f2a9c1@~/alice/journal").
func (v VersionAt) String() string { return withStore(string(v.ID), v.Store) }

// Short: the ID as a person is shown it (ShortVersion), with the same
// suffix as String.
func (v VersionAt) Short() string { return withStore(ShortVersion(v.ID), v.Store) }

// Abbrev: v named by the first n characters of its ID where the ID is a
// git commit's whole id (40 or 64 hex digits, as ShortVersion cuts it),
// which a store still resolves while no other commit starts so; any
// other ID whole. The store kept: an address that hands v back (Changes'
// undo_refused) stays short. For a person, Short.
func (v VersionAt) Abbrev(n int) VersionAt {
	if s := string(v.ID); n > 0 && n < len(s) && ShortVersion(v.ID) != s {
		v.ID = Version(s[:n])
	}
	return v
}

// IsZero: no version.
func (v VersionAt) IsZero() bool { return v == VersionAt{} }

func withStore(id string, key StoreKey) string {
	if key == "" {
		return id
	}
	return id + "@" + string(key)
}

// ParseVersionAt: the version text names, of the form alone (nothing
// looked up; whether a store has it, or is one of the wiki's, is the
// router's to say): an ID (ASCII letters and digits, at most 64, as
// VersionForm takes before any store is asked), then optionally "@" and
// a store key: folders joined by "/", each of lower-case letters,
// digits, "-", "_", "." and "~", none empty, "." or "..", none starting
// with "-", at most 255 bytes in all. False for anything else (a second
// "@", whitespace, ",", an upper-case key, an empty one).
func ParseVersionAt(text string) (VersionAt, bool) {
	id, key, suffixed := strings.Cut(text, "@")
	if !versionText(id) || suffixed && !storeKeyText(key) {
		return VersionAt{}, false
	}
	return VersionAt{Store: StoreKey(key), ID: Version(id)}, true
}

// storeKeyText: key is written as ParseVersionAt takes a store's key.
func storeKeyText(key string) bool {
	if key == "" || len(key) > storeKeyMax {
		return false
	}
	for _, folder := range strings.Split(key, "/") {
		if folder == "" || folder == "." || folder == ".." || folder[0] == '-' {
			return false
		}
		for _, c := range []byte(folder) {
			if (c < '0' || c > '9') && (c < 'a' || c > 'z') && !strings.ContainsRune("-_.~", rune(c)) {
				return false
			}
		}
	}
	return true
}
