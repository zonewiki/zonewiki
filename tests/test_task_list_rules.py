"""The task lists' rules (public/js/tasklistrules.js) in Node: who sees and
writes the tasks of a list, and what the list is called.

They run over the lists below as the server gives them (data-lists:
listChoice in go/internal/web/tasksembed.go): the main space's, a made
space's, a private one, one whose space has no title, and lists the page
doesn't know. The tests skip
without Node.
"""

import json
import shutil
import subprocess
from pathlib import Path

import pytest

PUBLIC = Path(__file__).resolve().parent.parent / "public"

pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="node not installed")

# The lists alice sees. In recipes bob only reads, garden she only reads.
LISTS = """
const choices = () => [
  { ref: 'cellar/wine', private: false, space: 'cellar' },
  { ref: 'garden/beds', private: false, space: 'garden', space_title: 'Garden', group: 'garden', members: ['alice', 'cara'], reads: true },
  { ref: 'private/todo', private: true, space: 'private', space_title: 'Private (home)' },
  { ref: 'recipes/todo', private: false, space: 'recipes', space_title: 'Recipes', group: 'recipes', members: ['alice', 'bob'], owns: true },
  { ref: 'todo', private: false, space: 'main', space_title: 'Our wiki' },
  { ref: 'work', private: false, space: 'main', space_title: 'Our wiki' },
];
const people = { me: 'alice', users: new Set(['alice', 'bob', 'cara']), unfollowed: new Set(), listSince: () => '',
  writers: { recipes: { names: ['alice'] }, garden: { names: ['alice'], readers: true } } };
const rules = (more = {}) => listRules({ choices: choices(), people, inboxPrivate: true, ...more });
"""


def run_rules(tmp_path: Path, body: str):
    """What body puts in `out`, with rules() at hand."""
    (tmp_path / "js").mkdir()
    shutil.copy(PUBLIC / "tasks-core.js", tmp_path)
    for name in ("tasklistrules.js", "mdtext.js", "layout.js"):
        shutil.copy(PUBLIC / "js" / name, tmp_path / "js")
    (tmp_path / "package.json").write_text('{"type": "module"}', encoding="utf-8")
    script = tmp_path / "run.js"
    script.write_text(f"import {{ listRules }} from './js/tasklistrules.js';\n{LISTS}\nlet out;\n{body}\n"
                      "process.stdout.write(JSON.stringify(out, (k, v) => v instanceof Set ? [...v] : v));\n", encoding="utf-8")
    done = subprocess.run(["node", str(script)], capture_output=True, text=True, timeout=30)
    assert done.returncode == 0, done.stderr
    return json.loads(done.stdout)


# The list and its name, on a card as in a dialog, sharing or not.
NAMES = [
    ("todo", "todo"),
    ("work", "work"),
    ("recipes/todo", "Recipes / todo"),
    ("private/todo", "Private (home) / todo"),    # another of hers is titled Private
    ("cellar/wine", "cellar / wine"),    # its space has no title
    # Not known: the title of its space where a known list has it.
    ("new", "new"),
    ("recipes/new", "Recipes / new"),
    ("zoo/new", "zoo / new"),
]


def test_what_a_list_is_called(tmp_path):
    refs = [ref for ref, _ in NAMES]
    assert run_rules(tmp_path, f"out = {json.dumps(refs)}.map(rules().listLabel);") == [name for _, name in NAMES]


EVERYONE = ["alice", "bob", "cara"]
LIST, PRIVATE_LIST = "List", "List (private: only you see it)"
# What holds of a list and of a task in it. widens: in which
# of TARGETS more people see it; narrows: who no longer sees it in
# recipes/todo (None: no one, or who sees it now can't be told).
TARGETS = ["todo", "garden/beds", "private/todo", "zoo/new"]
FACTS = {
    "todo": {
        "taskList": "todo", "isPrivateList": False, "listMembers": None, "listGroup": "", "spaceTitleOf": "Our wiki",
        "widens": [], "narrows": ["cara"], "ownsSpaceOf": False, "writesTask": True,
        "assignableIn": EVERYONE, "listTooltip": LIST},
    "recipes/todo": {
        "taskList": "recipes/todo", "isPrivateList": False, "listMembers": ["alice", "bob"], "listGroup": "recipes", "spaceTitleOf": "Recipes",
        "widens": ["todo"], "narrows": None, "ownsSpaceOf": True, "writesTask": True,
        "assignableIn": ["alice"], "listTooltip": "The group Recipes's list: only its members (alice, bob) see it and its tasks"},
    "garden/beds": {
        "taskList": "garden/beds", "isPrivateList": False, "listMembers": ["alice", "cara"], "listGroup": "garden", "spaceTitleOf": "Garden",
        "widens": ["todo"], "narrows": ["cara"], "ownsSpaceOf": False, "writesTask": False,
        "assignableIn": ["cara"], "listTooltip": "The group Garden's list: only its members (alice, cara) see it and its tasks"},
    "private/todo": {
        "taskList": "private/todo", "isPrivateList": True, "listMembers": None, "listGroup": "", "spaceTitleOf": "Private (home)",
        "widens": [], "narrows": None, "ownsSpaceOf": False, "writesTask": True,
        "assignableIn": EVERYONE, "listTooltip": PRIVATE_LIST},
    "cellar/wine": {   # its space has no title
        "taskList": "cellar/wine", "isPrivateList": False, "listMembers": None, "listGroup": "", "spaceTitleOf": "cellar",
        "widens": ["todo"], "narrows": None, "ownsSpaceOf": False, "writesTask": True,
        "assignableIn": EVERYONE, "listTooltip": LIST},
    # Not known (its space couldn't be read, or it was made since): its
    # address says whether it is the main space's, which everyone sees.
    "zoo/new": {
        "taskList": None, "isPrivateList": False, "listMembers": None, "listGroup": "", "spaceTitleOf": "zoo",
        "widens": ["todo"], "narrows": None, "ownsSpaceOf": False, "writesTask": True,
        "assignableIn": EVERYONE, "listTooltip": LIST},
    "recipes/new": {   # within its space: the same people
        "taskList": None, "isPrivateList": False, "listMembers": None, "listGroup": "", "spaceTitleOf": "Recipes",
        "widens": ["todo"], "narrows": None, "ownsSpaceOf": False, "writesTask": True,
        "assignableIn": ["alice"], "listTooltip": LIST},
    "garden/new": {   # who sees it: the members of a known list of its space
        "taskList": None, "isPrivateList": False, "listMembers": None, "listGroup": "", "spaceTitleOf": "Garden",
        "widens": ["todo"], "narrows": ["cara"], "ownsSpaceOf": False, "writesTask": True,
        "assignableIn": ["bob", "cara"], "listTooltip": LIST},
    "new": {
        "taskList": None, "isPrivateList": False, "listMembers": None, "listGroup": "", "spaceTitleOf": "Our wiki",
        "widens": [], "narrows": ["cara"], "ownsSpaceOf": False, "writesTask": True,
        "assignableIn": EVERYONE, "listTooltip": LIST},
}


def test_who_sees_and_writes_a_lists_tasks(tmp_path):
    facts, own = run_rules(tmp_path, f"""
        const widens = (r, task) => {json.dumps(TARGETS)}.filter(to => r.widens(task, to));
        out = [Object.fromEntries({json.dumps(list(FACTS))}.map(ref => {{
          const r = rules(), task = {{ list: ref, private: ref.startsWith('private/') }};
          const of = (names, x) => names.map(name => [name, r[name](x)]);
          return [ref, Object.fromEntries([
            ...of(['taskList', 'ownsSpaceOf', 'writesTask'], task),
            ...of(['isPrivateList', 'listMembers', 'listGroup', 'spaceTitleOf', 'assignableIn', 'listTooltip'], ref),
            ['widens', widens(r, task)], ['narrows', r.narrows(task, 'recipes/todo')]])];
        }}))];
        out.push(widens(rules(), {{ list: 'recipes/todo', private: true }}));""")
    assert facts == FACTS
    assert own == []   # a task that is its user's alone stays so


def test_the_inbox_and_no_task(tmp_path):
    """No list: the user's alone in their own Inbox, everyone's in another."""
    got = run_rules(tmp_path, """
        out = [true, false].map(inboxPrivate => {
          const r = rules({ inboxPrivate });
          return [r.isPrivateList(''), r.widens({ list: 'recipes/todo' }, ''), r.listTooltip('list:inbox'), r.listTooltip('none'), r.listTooltip('-list:Private/Todo')];
        });
        out.push([rules().writesTask(null), rules().writesTask({ list: '' })]);""")
    assert got == [
        [True, False, *["In your Inbox: only you see it"] * 2, PRIVATE_LIST],
        [False, True, *["In the Inbox: in no list"] * 2, PRIVATE_LIST],
        [False, True]]


def test_the_people_are_read_when_asked(tmp_path):
    """A page is told who can be given a task after its app has started."""
    assert run_rules(tmp_path, """
        const late = { ...people, users: null }, r = rules({ people: late });
        out = [r.assignableIn('todo')];
        late.users = people.users;
        out.push(r.assignableIn('todo'));""") == [[], EVERYONE]


def test_the_order_of_the_lists(tmp_path):
    """The main space's first, then by space and name as they read."""
    assert run_rules(tmp_path, "const r = rules(); out = [...r.listSet].sort(r.byListLabel);") == [
        "todo", "work", "cellar/wine", "garden/beds", "private/todo", "recipes/todo"]


def test_a_list_made_meanwhile(tmp_path):
    """Known from then on, in its place by name; one the page has stays."""
    added, refs, label, private, members, known = run_rules(tmp_path, f"""
        const r = rules(), kept = r.listChoices;
        out = [[r.add({{ ref: 'private/plans', private: true, space: 'private', space_title: 'Private' }}),
            r.add({{ ref: 'recipes/cakes', space: 'recipes', space_title: 'Recipes', group: 'recipes', members: ['alice'] }}),
            r.add({{ ref: 'todo', private: true }}), r.add({{}})],
          kept.map(l => l.ref), ['private/plans', 'recipes/cakes'].map(r.listLabel),
          ['private/plans', 'recipes/cakes', 'todo'].map(ref => [r.isPrivateList(ref), r.privateLists.has(ref)]),
          r.listMembers('recipes/cakes'), r.taskList({{ list: 'recipes/cakes' }})];""")
    assert added == [True, True, False, False]
    assert refs == ["garden/beds", "recipes/cakes", "private/plans", "private/todo", "recipes/todo", "todo", "cellar/wine", "work"]
    assert label == ["Private / plans", "Recipes / cakes"]
    assert private == [[True, True], [False, False], [False, False]]
    assert (members, known) == (["alice"], "recipes/cakes")


def test_a_task_is_followed_with_its_list_but_one_unfollowed(tmp_path):
    """Unfollowed are bare ids, which a task's name may say with its space."""
    assert run_rules(tmp_path, """
        const { listSince } = rules({ choices: [{ ref: 'recipes/todo', following: '2026-01-01' }, { ref: 'todo' }],
          people: { ...people, unfollowed: new Set(['a']) } });
        out = [['b', 'recipes/todo'], ['b@recipes', 'recipes/todo'], ['a', 'recipes/todo'], ['a@recipes', 'recipes/todo'], ['b', 'todo']]
          .map(([id, list]) => listSince({ id, list }));""") == ["2026-01-01", "2026-01-01", "", "", ""]
