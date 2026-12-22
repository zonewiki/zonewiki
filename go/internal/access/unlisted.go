// What a listing by the parts of the wiki (EveryPart) couldn't say: the
// parts that failed, whose pages are unknown, never gone.

package access

import (
	"context"
	"slices"
	"strings"
	"zonewiki/internal/storage"
)

// Unlisted: what a listing of the wiki's pages left out, where it was made
// part by part (ByParts); the zero one's listing was whole, nothing left
// out. It is asked of a page the listing lacks before that is read as
// deleted (Has), and of an asker before they are given an answer without it
// (SeenBy). It names no space to anyone.
type Unlisted struct {
	ac             *Access // nil: the listing was whole
	listed, failed []string
}

// Has: whether rel, a page or a folder, is there can't be told: it lies in
// no part that was listed, so in one that failed, or in none (no one's now:
// a user's folder without a space's file), which isn't gone either.
func (u Unlisted) Has(rel string) bool {
	return u.ac != nil && !lieIn(rel, u.listed)
}

// Failed: rel, a page or a folder, lies in a part that couldn't be listed;
// false in a space whose store isn't made yet, which is no part and holds
// nothing: for what is said of a space there is, where Has would tell its
// being empty as unread.
func (u Unlisted) Failed(rel string) bool { return lieIn(rel, u.failed) }

// FailedParts: the parts that couldn't be listed, for what is kept of their
// pages across requests: it names spaces its asker may not see.
func (u Unlisted) FailedParts() []string { return slices.Clone(u.failed) }

// SeenBy: a part that couldn't be listed is a place user sees, judged now
// and by the part (PlaceIn): they are told that a part couldn't be read;
// who sees none of them is told nothing, and what they see was all listed.
func (u Unlisted) SeenBy(user Asker) bool {
	return slices.ContainsFunc(u.failed, func(part string) bool { return u.ac.Sees(u.ac.PlaceIn(part), user) })
}

// lieIn: rel is one of the folders or lies in one.
func lieIn(rel string, folders []string) bool {
	return slices.ContainsFunc(folders, func(f string) bool { return rel == f || strings.HasPrefix(rel, f+"/") })
}

// ByParts: list asked of each part of the wiki by itself (EveryPart; what
// it lists is storage.Under(part)), and what is left out: a part whose list
// failed, and one that came or went meanwhile, which may have been listed
// as empty; its caller keeps nothing of such a part (Unlisted.Failed). A
// part's failure is in the log, once per cause. The error where the parts
// can't be told, or ctx ended: nothing is known then.
func (ac *Access) ByParts(ctx context.Context, list func(in storage.Scope, part string) error) (Unlisted, error) {
	parts, err := ac.EveryPart()
	if err != nil {
		return Unlisted{}, err
	}
	u := Unlisted{ac: ac}
	for _, part := range parts {
		err := list(storage.Under(part), part)
		if ctx.Err() != nil {
			return Unlisted{}, ctx.Err()
		}
		if err != nil {
			ac.partsSaid.Failed(part, "", "the pages of "+part+" couldn't be listed: "+err.Error())
			u.failed = append(u.failed, part)
			continue
		}
		ac.partsSaid.Answered(part, "")
		u.listed = append(u.listed, part)
	}
	now, err := ac.EveryPart()
	if err != nil {
		return Unlisted{}, err
	}
	for _, part := range now {
		if !slices.Contains(parts, part) {
			u.failed = append(u.failed, part)
		}
	}
	u.listed = slices.DeleteFunc(u.listed, func(part string) bool {
		gone := !slices.Contains(now, part)
		if gone {
			u.failed = append(u.failed, part)
		}
		return gone
	})
	return u, nil
}
