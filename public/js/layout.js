// The wiki's folder layout the browser code spells: the folder of every
// space's pages, the mark of the folder in it that holds the users' private
// ones (one character), and that folder. Package place's SpacesDir,
// UserMark and UsersDir, which a Go test (internal/shared/layoutjs_test.go)
// holds these to; no other file of public/ spells spaces/ (the same test).
export const SPACES = 'spaces';
export const USER_MARK = '~';
export const USERS = `${SPACES}/${USER_MARK}`;
