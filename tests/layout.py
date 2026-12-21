"""Where Zonewiki keeps things in a wiki's folder, as the tests expect it:
each path spelled once, so a change of the layout changes a function here
rather than every test that reads or writes a file (How spaces are kept
in docs/spec/spaces.md, Task files in docs/spec/tasks.md).

Every space is a folder at the wiki's top, a repository of its own, named
by its key: MAIN ("main") for the main space, space(name) for a made one,
own(user) (~/<user>/home) for a personal space, private(user, name)
(~/<user>/<name>) for a private one. The functions for what a space keeps
take that folder first. A page's wiki rel (what write_page, /page/… and
the history take) is page(folder, slug). Tests of the layout itself spell
their paths out.

An upload's URL is an address, not a folder: upload_url and task_upload_url
spell it, apart from the folder it is kept in.
"""

MAIN = "main"                                     # the main space's folder and key


def _join(*parts):
    return "/".join(p for p in parts if p != "")


def own(user, *rest):
    """A personal space's folder, or a path in it: own("alice", "diary") is ~/alice/home/diary."""
    return _join(f"~/{user}/home", *rest)


def space(name, *rest):
    """A made space's folder, or a path in it: space("dev", "plans") is dev/plans."""
    return _join(name, *rest)


def private(user, name, *rest):
    """A private space's folder, or a path in it: private("alice", "shed", "x") is ~/alice/shed/x."""
    return _join(f"~/{user}/{name}", *rest)


def page(folder, slug):
    """A page's wiki rel, by its space's folder and its slug there: page(MAIN, "plans") is main/plans."""
    return _join(folder, slug)


def uploads(folder=MAIN, name=None):
    """A place's uploads, or one of them."""
    return _join(folder, "_assets", name or "")


def tasks(folder=MAIN, *rest):
    """A place's task files' folder, or a path in it."""
    return _join(folder, "_tasks", *rest)


def lists_file(folder=MAIN):
    """A place's lists and their settings (lists.json)."""
    return tasks(folder, "lists.json")


def lists_dir(folder=MAIN):
    """The folder of a place's lists."""
    return tasks(folder, "lists")


def list_dir(folder, name):
    """A list's folder in a place."""
    return _join(lists_dir(folder), name)


def tasks_file(folder=MAIN, list=None):
    """The open tasks of a list, or of a place's tasks in no list."""
    return _join(list_dir(folder, list) if list is not None else tasks(folder), "tasks.json")


def closed_file(folder=MAIN, month=None, list=None):
    """The closed tasks of a list or a place, of a month (YYYY-MM) or the latest."""
    return _join(list_dir(folder, list) if list is not None else tasks(folder),
                 f"closed-{month}.json" if month is not None else "closed.json")


def task_files(folder, task_id):
    """The folder of a task's own files, kept by its place."""
    return tasks(folder, "files", task_id)


def task_upload(folder, task_id, name=None):
    """A task's uploads, or one of them."""
    return _join(task_files(folder, task_id), "_assets", name or "")


def member_list(name):
    """A space's member list and title (main for the main space's)."""
    return f".zone/spaces/{name}"


def upload_url(space, name):
    """An upload's URL: the space's name in URLs (MAIN, "dev", "~alice", or
    "~alice/trips" for a folder in it) and the file's name; the main
    space's are /_assets/<name>."""
    return f"/spaces/{space}/_assets/{name}" if space != MAIN else f"/_assets/{name}"


def task_upload_url(task_id, name):
    """The URL of one of a task's uploads."""
    return f"/_tasks/files/{task_id}/_assets/{name}"


def private_space_file(user, name=None):
    """A private space's file (its title), or the folder of a user's: kept beside the member lists."""
    return _join(f".zone/spaces/~{user}", name or "")
