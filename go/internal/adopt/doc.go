// Package adopt: the pure parts of `zonewiki space adopt SOURCE SPACE`,
// which makes a git repository outside the wiki, one Zonewiki didn't make,
// the repository of a new space: whether the key may be a space's
// (KeyKind), the checks that read the source's .git (Check), the copy of
// its objects a stage fetches from (MakeSkeleton), and what is refused of
// the fetched head (TreeRefusals, AttributesRefuse). No git runs here, no
// Store is opened and nothing is written in the source: the command
// (go/adopt.go) runs git in the stage it makes, takes the locks and writes
// the space.
//
// Every read fails closed: a path that can't be read, a system that can't
// answer (ErrUnsupported) or an answer that is missing refuses with its
// row's word, never reads as "nothing there". The reasons are
// reformat.Refusal's, all of a run's collected (reformat.Refused).
package adopt
