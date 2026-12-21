"""Zonewiki's words as the tests expect them: each sentence spelled once,
built from its parts the way the server builds it, so a change of wording
changes one function here rather than every test that asserts it.
Imported as say (from tests import said as say): tests call what they
were told said.

The words are written out, not read from the server's catalog
(go/internal/wiki/messages_*.go, placewords.go, the templates and the
browser's code): a word changed there by accident fails the tests.

Most functions take their parts as keywords. Where a test asserts the
start of a sentence, the parts after it are left out (None): the text
stops before the first part missing. A part before the sentence's verb
(who loses it, what moves) may be left out too: the text then starts at
the verb, as the tests that assert the middle of a sentence have it.
"""

# ── Names ──────────────────────────────────────────────────────────────

MAIN = "the main space"                         # msgSpaceMain


def personal(user):
    """A user's personal space as a move's question names it (msgSpacePersonal)."""
    return f"the personal space of {user}"


def quoted(name):
    """A page's or a task's name in quotes (msgQuoted)."""
    return f"“{name}”"


def pages(count, first=None):
    """Several pages that move, by their number and the first (msgMovePages)."""
    return f"{count} pages" + (f" ({first} …)" if first is not None else "")


def the_list(name):
    """A list that moves (msgListQuoted)."""
    return f"the list “{name}”"


def every_task_of(name):
    """A list's tasks moved into another space's list (msgListTasksQuoted)."""
    return f"every task of “{name}”"


def names(*who):
    """Names in a row, the last after "and" (NamesAnd): "bob, dana and erin"."""
    if len(who) == 1:
        return who[0]
    return ", ".join(who[:-1]) + " and " + who[-1]


def sees(*who):
    """A member list (or people) with its verb (msgListSees, msgListSee):
    "@dev sees", "alice and carol see"."""
    return names(*who) + (" see" if len(who) > 1 else " sees")


def tilde_in_name(slug):
    """Why a page's name with a "~" outside the users' folder is no page's,
    the users' folders' spelling before (spaces/~alice/x) among them
    (msgPageNameTilde): of the name alone, not of who is there."""
    return (f'A page or folder can\'t have a "~" in its name ("{slug}"): only the folder of the '
            "personal spaces is called so, and a personal space's pages are in spaces/~/<name>/.")


def _upto(*parts):
    """The parts joined up to the first one missing (None)."""
    out = ""
    for p in parts:
        if p is None:
            break
        out += p
    return out


def _part(text, *values):
    """text, or None where one of its values is missing."""
    return None if any(v is None for v in values) else text


# ── A move to another space, asked first ───────────────────────────────

def loses(who=None, what=None, left=None, gains=None, space=None, seen=None):
    """Who will no longer see what moves (msgSpaceMoveLose, msgSpaceMoveBoth;
    a page's, msgMoveAskLose, goes on: "Links to it on pages …"): "bob will no longer
    see “plans”, moved out of the main space: in dev, @dev sees it." With
    gains, who will see it for the first time ("…, moved out of dev, and
    bob will: in ops, …"). seen: who sees it there, with its verb (sees)."""
    return _upto(_part(f"{who} ", who) or "", "will no longer see", _part(f" {what}", what),
                 _part(f", {leaving(left, gains, space, seen)}", left))


def leaving(left, gains=None, space=None, seen=None):
    """The part of loses from the space it leaves on: "moved out of the main space: in dev, @dev sees it."."""
    return _upto(f"moved out of {left}", _part(f", and {gains} will", gains) or "",
                 _part(f": in {space}, ", space), _part(f"{seen} it.", seen))


def gains(what=None, seen_by=None, space=None, now=None, new=None):
    """Who will see what moves for the first time (msgMoveAskGain): "“p”
    will be seen by @dev (dev). Now alice sees it. New to it: carol and
    vera." seen_by: the space's member list; space: its title; now: who
    sees it now, with its verb (sees); new: who is new to it. now="" ends
    the text after the first sentence, new="" after "New to it:"."""
    return _upto(_part(f"{what} ", what) or "", "will be seen by",
                 _part(f" {seen_by} ({space})", seen_by, space), _part(".", now),
                 f" {now_sees(now, new)}" if now else None)


def now_sees(now, new=None):
    """The end of gains: who sees it now, and who is new to it (new="": the words alone)."""
    return f"Now {now} it." + ("" if new is None else f" {new_to_it(new)}" + ("." if new else ""))


def new_to_it(who=""):
    """Who is new to what moves, without the sentence's end (msgMoveAskGain)."""
    return "New to it:" + (f" {who}" if who else "")


def same(what=None, space=None, seen=None, now=None):
    """What moves where the same people see it (msgMoveAskSame): "“p” moves
    to dev, and the same people see it there: @dev sees it, as @dev sees
    it now." Without space the text starts at "the same people"."""
    return _upto(_part(f"{what} ", what) or "", _part(f"moves to {space}, and ", space) or "",
                 "the same people see it there", _part(f": {seen} it", seen), _part(f", as {now} it now.", now))


def reads_only_no_ones(space, who):
    """What a task's or a list's move says of who it is given to and who
    only reads where it goes (msgSpaceMoveReadsOnly): "In ops, carol can
    only read: tasks given to them will count as no one's."."""
    return f"In {space}, {who} can only read: tasks given to them will count as no one's."


EARLIER_VERSIONS = "earlier versions"


def kept(asked, left, many=False):
    """A page's question with where its earlier versions stay (msgMoveAskKept,
    msgMoveAskKeptMany): asked "" gives " Its earlier versions stay with dev."."""
    return f"{asked} {'Their' if many else 'Its'} {EARLIER_VERSIONS} stay with {left}."


NOT_MOVED = "Not moved"                          # rename_page's refusal of a move not yet told yes (mcpwrite.go)


def not_moved(asked=""):
    """rename_page's answer to a move it asks first: "Not moved: " and the question."""
    return f"{NOT_MOVED}: {asked}"


def space_no_one(who):
    """An entry of a member list that names no one (msgSpaceNoOne), as the
    server refuses it and the member list's field marks it before."""
    return f"{who} names no user or group of this wiki."


# ── Changing who is in a space, asked first ────────────────────────────

def no_longer_sees_space(who, space=None):
    """The start of what taking people out of a space asks (msgSpaceTakesFrom,
    msgSpaceTakesShows, peopleSaid): "bob will no longer see The garden"."""
    return f"{who} will no longer see" + (f" {space}" if space is not None else "")


def will_see_space(who, space):
    """The start of what letting people in asks (msgSpaceShowsTo):
    "carol, dana, vera will see The garden"."""
    return f"{who} will see {space}"


def and_will_see_it(who):
    """Who is let in while others are taken out (msgSpaceTakesShows): "carol will see it"."""
    return f"{who} will see it"


def no_longer_writes_space(who, space):
    """Who still reads a space but no longer changes it (msgSpaceNoLongerWrites):
    "bob will read The garden but no longer change it."."""
    return f"{who} will read {space} but no longer change it."


def now_writes_space(who, space):
    """Who only read a space and will change it (msgSpaceNowWrites):
    "bob will change The garden, not only read it."."""
    return f"{who} will change {space}, not only read it."


SAVE_TO_CHANGE = "Save again to make the change."  # msgSpaceAskChange


# ── An ended space ─────────────────────────────────────────────────────

def space_ended(title):
    """What a change in an ended space is refused with (msgSpaceEndedClosed)."""
    return f"{title} has ended: nothing in it changes. Restore the space first (its owners or an admin, under Ended on Spaces)."


def space_made_private(title):
    """What a change in a space Make private ended is refused with
    (msgSpaceEndedPrivate): no restore offered, as none can be done, and no
    word of a private space of its name."""
    return f"{title} has ended: its owner closed it for good, so it can't be restored and nothing in it changes."

END_ALONE = ("You alone are in it, but an admin can restore it later and add members, "
             "who then read its pages' past.")  # msgSpaceEndAlone
END_ALONE_MAKE_PRIVATE = ("You alone are in it, but an admin can restore it later and add members, "
                          "who then read its pages' past: to take its pages along for good, "
                          "choose Make private instead.")  # msgSpaceEndAloneMakePrivate
END_ALONE_FILES = ("You alone are in it, but an admin can restore it later and add members, "
                   "who then read its pages' past and open its files.")  # msgSpaceEndAloneFiles
END_ALONE_FILES_MAKE_PRIVATE = ("You alone are in it, but an admin can restore it later and add members, "
                                "who then read its pages' past and open its files: to close it for good instead, "
                                "choose Make private, which takes its pages along and deletes the files they don't show."
                                )  # msgSpaceEndAloneFilesMakePrivate
END_FILES_STAY = ("Its files stay closed with it: no one opens them while it is removed, "
                  "and Restore brings them back.")  # msgSpaceEndFilesStay, after a delete's or move's question


def make_private_not_alone(title, user):
    """What Make private of a space with more than its one owning entry is
    refused with (msgMakePrivateNotAlone): what is in the way, what to do."""
    return (f"{title} can be made private only while you alone are in it, named in its member list as its owner, "
            f"not through a group, everyone or admins: first change its Members to {user}:owns alone.")


def make_private_space_there(name, title):
    """What Make private is refused with where the asker has a private
    space of its name (msgMakePrivateSpaceThere)."""
    return f"You have a private space {name} already, and {title} would become one of that name: remove that one under Only you, and rename or move its folder in your Private, first."


def restore_asks(title, who):
    """What Restore the space asks first (msgSpaceRestoreAsk, peopleSaid)."""
    return (f"Restore {title}? {who} will see it again and write in it as before. Its pages stay in its Deleted Pages, "
            "to restore from there, and connections given only some spaces don't get it back.")


def end_files_stay(title):
    """What End asks of a space that holds files and no page
    (msgSpaceEndFilesAsk)."""
    return (f"Remove {title}? It holds no pages; its files stay closed with it: no one opens them while it is removed, "
            "and Restore brings them back. Its name stays taken.")


RESTORE_FILES_BACK = "Its files come back with it."  # msgSpaceRestoreFiles


def end_lists_close(lists, open_tasks):
    """What End's question adds for a space with task lists
    (msgSpaceEndListsClose, msgTaskListsNamed): lists as "#a, #b",
    open_tasks as "1 open task"."""
    return (f"Its task lists {lists} ({open_tasks}) close with it: no one sees them while it is removed, "
            "and Restore brings them back as they were.")


def restore_lists_back(lists, open_tasks):
    """What Restore's question adds for a space with task lists
    (msgSpaceRestoreLists, msgTaskListsNamed)."""
    return f"Its task lists {lists} ({open_tasks}) come back as they were."


# ── Who sees what is kept in a place ───────────────────────────────────

EVERYONE = "everyone who uses the wiki"           # ListSeenBy, PageSeenBy, WhoOpens
PRIVATE_PAGE = "🔒 Only you see this page."        # the row above a private page's title (file_row)
PRIVATE_TASK = "Private: only you see this task."  # taskmodal.js
ONLY_YOU = "only you see it"                     # the lists' and tasks' marks and lines
MAIN_SEES = "the main space sees it"             # taskmodal.js


def page_mark(title, *people):
    """What the row under a space's page's title says after 👥, by the space's title (placeMark, WhoSees): "dev: alice and carol see this page"."""
    return f"{title}: {sees(*people)} this page"


SEEN_BY = "seen by"                              # PageSeenBy


def page_seen_in_space(title, entries, people, folder):
    """The line read_page adds to a made space's page (PageSeenBy)."""
    return (f"{SEEN_BY}: the space {title} ({entries}: {people}; its folder is {folder}/). "
            "Not for a page or task outside the space")


def page_seen_own(user, folder):
    """The line read_page adds to a private page (PageSeenBy)."""
    return f"{SEEN_BY}: only {user} (a private page, in {folder}/)"


def list_seen_main(title, who):
    """Who sees a list of the main space (ListSeenBy): "the space Wiki, the main space (alice and carol)"."""
    return f"the space {title}, the main space ({who})"


def list_seen_space(label, entries, who):
    """Who sees a made space's list (ListSeenBy): "the space recipes (alice: alice)"."""
    return f"the space {label} ({entries}: {who})"


def list_seen_own(user, folder):
    """Who sees a private list (ListSeenBy)."""
    return f"only {user} (a private list, in {folder}/)"


def list_space_main(title):
    """A list of the main space in a line of lists (ListSpaceSaid)."""
    return f"the space {title}, the main space"


def list_space(label):
    """A made space's list in a line of lists (ListSpaceSaid)."""
    return f"the space {label}"


LIST_SPACE_OWN = "private: only the user sees it"  # ListSpaceSaid


def created_list(ref=None, seen_by=None):
    """The first sentence of create_task_list's answer (mcptasks.go):
    "Created the list x, seen with its tasks by …"."""
    return _upto("Created the list", _part(f" {ref}", ref), _part(f", seen with its tasks by {seen_by}.", seen_by))


def who_opens_own(user):
    """Who opens a private upload (WhoOpens)."""
    return f"only {user} can open it"


EVERYONE_OPENS = f"{EVERYONE} can open it"         # WhoOpens


def members_see(label):
    """A space offered for a list or a page (listsweb.go, editweb.go, the templates): "Recipes (recipes): its members see it"."""
    return f"{label}: its members see it"


def space_sees(title):
    """Who sees a made space's list, as a task's dialog says it (taskmodal.js)."""
    return f"only the space {title} sees it"


def adds_to(seen, label=None):
    """Where a new task goes and who sees it (taskmodal.js): "Adds to the
    list team: the main space sees it."; without label, the Inbox."""
    return (f"Adds to the list {label}" if label is not None else "Adds to your Inbox") + f": {seen}."


def group_list(title, *members, tasks=True):
    """What the 👥 of a space's list says (tasks_page.html, tasks.js): "The
    group hiring's list: only its members see it and its tasks"; with
    members, the browser's, which names them; tasks=False stops after "see it"."""
    if members:
        return f"The group {title}'s list: only its members ({', '.join(members)}) see it and its tasks"
    return f"The group {title}'s list: only its members see it" + (" and its tasks" if tasks else "")


def space_list_mark(title):
    """The tooltip's end of a space's list in the rail (tasks_page.html)."""
    return f"(the space {title}'s: only its members see it)"


def no_private_space(name):
    """A list asked for in a private space the asker hasn't, theirs or
    another's (msgListNoPrivateSpace)."""
    return f"You have no private space called {name}"


SHARED_TASK_STAYS = ("A shared task stays shared: others have seen it. "
                     "Make a new task in your private list and copy the text")  # msgListSharedTaskStays


# ── Zonewiki's commit words ────────────────────────────────────────────

CHANGE_TASKS = "Change tasks"                     # a commit's tasks' files (partSaid)
MOVED_IN = "Moved in from another space"           # movedInMessage


def page_moved_away(slug):
    """The commit of a page's move in the repository it left (PageMovedAway)."""
    return f"Move the page {slug} to another space"


def page_moved_here(slug):
    """The commit of a page's move in the repository it came into (PageMovedHere)."""
    return f"Move the page {slug} in from another space"


REPOINT_MOVED_LIST = "Re-point links and pins to a moved list"
REPOINT_RENAMED_LIST = "Re-point links and pins to a renamed list"


def moved_out_page(what, whole=True):
    """A page moved to where the reader doesn't see (movedOutMessage); whole=False: its start."""
    return f"Moved “{what}”" + (" out of this space" if whole else "")


def repoint_links(to):
    """The commit that points links at a moved page (pointLinks)."""
    return f"Re-point links to {to}"


def move_list(name, place=None):
    """A list's move to another place (MoveListTo); place as placeWords says it (MAIN, in_space)."""
    return f"Move list #{name}" + (f" to {place}" if place is not None else "")


def in_space(name):
    """A made space as a list's place is said (msgListPlaceGroup): "the space hiring"."""
    return f"the space {name}"
