// The wiki's folder layout the browser code spells: the folder of every
// space's pages, the mark of the folder in it that holds the users' private
// ones (one character), and that folder. Package place's SpacesDir,
// UserMark and UsersDir, which a Go test (internal/shared/layoutjs_test.go)
// holds these to; no other file of public/ spells spaces/ (the same test).
export const SPACES = 'spaces';
export const USER_MARK = '~';
export const USERS = `${SPACES}/${USER_MARK}`;

// The names of a store per space (place.StoreOf, js/mdtext.js storeOf): the
// main space's, a made space's (a group's name, not one of the words no
// space may be called), a user's, and the page no private space may be
// named (place's MainSpaceName, GroupNameRE, the words SpaceName refuses,
// UserNameRE and IndexPage; held to them by the same test).
export const MAIN_SPACE = 'main';
export const SPACE_NAME_RE = /^[a-z0-9][a-z0-9-]{0,39}$/;
export const NO_SPACE_NAMES = ['private', 'main', 'everyone', 'admins', 'shared'];
export const USER_NAME_RE = /^[a-z0-9]+(-[a-z0-9]+)*$/;
export const INDEX_PAGE = 'index';

// The name of a user's personal space in a store per space (~/<user>/home),
// as package place's folder of it has it (the same test).
export const PERSONAL_SPACE = 'home';
