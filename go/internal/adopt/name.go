// The name rows of design-8 4.3 that need no registry: whether SPACE,
// as the command names it (SOURCE is what it adopts), is a store's key a
// space can be adopted into, and which kind of space. Whether the name is
// taken, listed or its user known is the registry's (the spaces' book,
// .zone/repos).

package adopt

import (
	"fmt"
	"slices"

	"zonewiki/internal/place"
	"zonewiki/internal/reformat"
)

// The kinds of space a key is adopted as (KeyKind): a made space
// (<name>), a private one (~/<user>/<name>), a user's personal space
// (~/<user>/home), as place's FolderOwner reads the key's owner.
const (
	KindMade     = "made"
	KindPrivate  = "private"
	KindPersonal = "personal"
)

// storeKey: whether key is a store's key in a store per space, read as
// place reads one (main, a space, ~/<user>/<private space>).
func storeKey(key string) bool {
	k, inner, ok := place.StoreOf(key + "/x")
	return ok && k == key && inner == "x"
}

// KeyKind: the kind of space the store key names, read from its names
// alone as place reads a store's key; else the name row's refusal: a key
// not spelled as StoreOf reads it (a path with "..", a trailing "/", a
// capital, a name no space may have), main (the main space, which a
// format always made: O4 a), and a made space's name reserved under one
// store per space (place.ReservedSpaceNames).
func KeyKind(key string) (string, error) {
	refuse := func(why string, args ...any) (string, error) {
		return "", reformat.Refusal{Word: "name", Text: fmt.Sprintf(why, args...)}
	}
	switch {
	case !storeKey(key):
		return refuse("%q is no space's folder as Zonewiki names one: a made space's name (dev), ~/<user>/<private space> or ~/<user>/home", key)
	case key == place.MainSpaceName:
		return refuse("main is the main space's folder, which the format made: adopt the folder as a made space instead")
	case slices.Contains(place.ReservedSpaceNames, key):
		return refuse("%s is a name no made space may have where each space is a repository of its own", key)
	}
	owner, ok := place.FolderOwner(key)
	if !ok { // storeKey took it, so not reached: refused, never the zero owner's made space
		return refuse("%q is no space's folder as Zonewiki names one", key)
	}
	space, private := owner.Space()
	switch {
	case !owner.Personal(): // a group's: a made space
		return KindMade, nil
	case !private:
		return KindPersonal, nil // ~/<user>/home, its folder the personal space's
	case place.MakeablePrivateSpaceName(space):
		return KindPrivate, nil
	}
	return refuse("%q is no space's folder as Zonewiki names one", key)
}
