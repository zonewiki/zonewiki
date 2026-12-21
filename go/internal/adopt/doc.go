// Package adopt: the pure parts of `zonewiki space adopt FOLDER`
// (design-8 of the "one git repo per space" plan), which makes a folder
// holding a git repository Zonewiki didn't make a space: the checks that
// read the folder's files (Check, HeadStill: design-8 4.1), the compare of
// the folder with the staged checkout, the folder's fingerprint and the
// adopt's journal. No git runs here and no Store is opened: the command
// (go/adopt.go) runs git in the stage it makes, takes the locks and
// writes the space.
//
// Every read fails closed: a path that can't be read, a system that can't
// answer (ErrUnsupported) or an answer that is missing refuses with its
// row's word, never reads as "nothing there". The reasons are
// reformat.Refusal's, all of a run's collected (reformat.Refused).
package adopt
