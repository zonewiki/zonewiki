"""Where Zonewiki keeps things in a wiki's folder, as the tests expect it:
each path spelled once, so a change of the layout changes a function here
rather than every test that reads or writes a file (Where things are kept
in docs/spec/spaces.md, Task files in docs/spec/tasks.md).

A place's folder: own(user) for a personal space, space(name) for a made
one, "" (MAIN) for the main space, which is the wiki's top. The functions
for what a place keeps take that folder first. Tests of the layout itself
(the upgrade's, the access probes' tables) spell their paths out.
"""

MAIN = ""                                         # the main space's folder: the wiki's top


def _join(*parts):
    return "/".join(p for p in parts if p != "")


def own(user, *rest):
    """A personal space's folder, or a path in it: own("alice", "diary") is spaces/~/alice/diary."""
    return _join(f"spaces/~/{user}", *rest)


def space(name, *rest):
    """A made space's folder, or a path in it: space("dev", "plans") is spaces/dev/plans."""
    return _join(f"spaces/{name}", *rest)


def uploads(folder=MAIN, name=None):
    """A place's uploads, or one of them."""
    return _join(folder, "_assets", name or "")


def tasks(folder=MAIN, *rest):
    """A place's task files' folder, or a path in it."""
    return _join(folder, "_tasks", *rest)


def lists_file(folder=MAIN):
    """A place's lists and their settings (lists.json)."""
    return tasks(folder, "lists.json")


def list_dir(folder, name):
    """A list's folder in a place."""
    return tasks(folder, "lists", name)


def tasks_file(folder=MAIN, list=None):
    """The open tasks of a list, or of a place's tasks in no list."""
    return _join(list_dir(folder, list) if list is not None else tasks(folder), "tasks.json")


def closed_file(folder=MAIN, month=None, list=None):
    """The closed tasks of a list or a place, of a month (YYYY-MM) or the latest."""
    return _join(list_dir(folder, list) if list is not None else tasks(folder),
                 f"closed-{month}.json" if month is not None else "closed.json")


def moved_out_file(folder=MAIN):
    """What a place keeps of the tasks that moved out of it."""
    return tasks(folder, "movedout.json")


def task_files(folder, task_id):
    """The folder of a task's own files, kept by its place."""
    return tasks(folder, "files", task_id)


def task_upload(folder, task_id, name=None):
    """A task's uploads, or one of them."""
    return _join(task_files(folder, task_id), "_assets", name or "")


def member_list(name):
    """A space's member list and title (main for the main space's)."""
    return f".zone/spaces/{name}"
