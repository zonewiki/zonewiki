"""Tests for the pure client-side tasks logic in public/tasks-core.js.

The module is DOM-free, so these tests import it in Node (``node -e``) and
compare JSON output. They skip automatically when Node is not installed.
"""

import json
import shutil
import subprocess
import tempfile
from pathlib import Path

import pytest

CORE = Path(__file__).resolve().parent.parent / "public" / "tasks-core.js"

pytestmark = pytest.mark.skipif(shutil.which("node") is None,
                                reason="node not installed")


# tasks-core.js as an .mjs file: an older Node only loads a file as an ES
# module by that extension (there is no package.json to say so).
CORE_MJS = Path(tempfile.mkdtemp(prefix="taskscore_")) / "tasks-core.mjs"
CORE_MJS.write_text(CORE.read_text(encoding="utf-8"), encoding="utf-8")


def run_core(expr: str) -> object:
    """Evaluate an expression against TasksCore in Node and return it as JSON."""
    script = (
        f"import TasksCore from {json.dumps(CORE_MJS.as_uri())};"
        f"process.stdout.write(JSON.stringify({expr}));"
    )
    out = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True)
    assert out.returncode == 0, out.stderr
    return json.loads(out.stdout)


TODAY = "2026-07-26"


class TestDates:
    def test_add_days(self):
        assert run_core("TasksCore.addDays('2026-07-26', 6)") == "2026-08-01"
        assert run_core("TasksCore.addDays('2026-03-01', -1)") == "2026-02-28"



class TestLocale:
    """Dates in the wiki's locale; without one, US English with weeks from Monday."""

    def test_settings_from_the_body(self):
        assert run_core("TasksCore.dateSettings({})") == {"locale": "", "iso": False}
        assert run_core("TasksCore.dateSettings({locale: 'de-AT', dateFormat: 'iso'})") == {"locale": "de-AT", "iso": True}

    def test_short_date(self):
        assert run_core("TasksCore.shortDate('2026-10-05', '2026-10-18')") == "Oct 5"
        assert run_core("TasksCore.shortDate('2025-10-05', '2026-10-18')") == "Oct 5, 2025"
        assert run_core("TasksCore.shortDate('2026-10-05', '2026-10-18', {locale: 'en-GB'})") == "5 Oct"
        assert run_core("TasksCore.shortDate('2026-10-05', '2026-10-18', {locale: 'de-AT'})") == "5. Okt."

    def test_iso(self):
        iso = "{locale: 'de-AT', iso: true}"
        assert run_core(f"TasksCore.shortDate('2026-10-05T09:30', '2026-10-18', {iso})") == "2026-10-05"
        assert run_core(f"TasksCore.shortDate('2025-10-05', '2026-10-18', {iso})") == "2025-10-05"
        assert run_core("TasksCore.fullDayLabel('2026-10-21', {iso: true})") == "Wed 2026-10-21"
        assert run_core("TasksCore.longDayLabel('2026-10-21', {iso: true})") == "Wed 2026-10-21"
        assert run_core("TasksCore.longDayLabel('2026-10-21', {})") == "Wed, Oct 21"
        labels = run_core(f"TasksCore.boardBuckets([], '{TODAY}', '', {{iso: true}}).map(s => s.label)")
        assert "Tue 2026-07-28" in labels

    def test_week_start(self):
        assert run_core("TasksCore.weekStart('')") == 1
        assert run_core("TasksCore.weekStart('de-AT')") == 1
        assert run_core("TasksCore.weekStart('en-US')") == 0

    def test_calendar_heads_and_title(self):
        assert run_core("TasksCore.weekdayNames('', 1)") == ["Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"]
        assert run_core("TasksCore.weekdayNames('en-US', 0)") == ["Su", "Mo", "Tu", "We", "Th", "Fr", "Sa"]
        assert run_core("TasksCore.weekdayNames('de-AT', 1)") == ["Mo", "Di", "Mi", "Do", "Fr", "Sa", "So"]
        assert run_core("TasksCore.monthTitle(2026, 9)") == "October 2026"
        assert run_core("TasksCore.monthTitle(2026, 9, 'de-AT')") == "Oktober 2026"

    def test_board_day_labels(self):
        labels = run_core(f"TasksCore.boardBuckets([], '{TODAY}', '', {{locale: 'de-AT'}}).map(s => s.label)")
        assert "Di., 28." in labels   # 2026-07-28, a Tuesday


class TestOrders:
    def _sorted(self, fn, tasks):
        return run_core(f"{json.dumps(tasks)}.sort(TasksCore.{fn}).map(t => t.id)")

    def test_open_order_unsorted_newest_first_then_sorted(self):
        assert self._sorted("byOpenOrder", [
            {"id": "s1", "sort_order": 1},
            {"id": "old", "created_at": "2026-07-25T09:00"},
            {"id": "s0", "sort_order": 0},
            {"id": "new", "created_at": "2026-07-26T09:00"},
        ]) == ["new", "old", "s0", "s1"]


class TestBoardBuckets:
    def _by_key(self, tasks):
        sections = run_core(f"TasksCore.boardBuckets({json.dumps(tasks)}, '{TODAY}')")
        return {s["key"]: [t["id"] for t in s["tasks"]] for s in sections}

    def test_grouping_is_by_start_date(self):
        by_key = self._by_key([
            {"id": "1", "title": "starts tomorrow", "start_date": "2026-07-27"},
            {"id": "2", "title": "starts today, due later",
             "due_date": "2026-08-20", "start_date": TODAY},
            {"id": "3", "title": "overdue", "due_date": "2026-07-01"},
            {"id": "4", "title": "nothing"},
            {"id": "5", "title": "starts later", "start_date": "2026-09-01"},
        ])
        assert "overdue" not in by_key        # no section of its own
        assert by_key[TODAY] == ["2"]
        assert by_key["2026-07-27"] == ["1"]
        assert by_key["later"] == ["5"]
        assert sorted(by_key["unplanned"]) == ["3", "4"]

    def test_carried_over_tasks_share_todays_open_order(self):
        by_key = self._by_key([
            {"id": "recent", "start_date": "2026-07-24", "created_at": "2026-07-02T09:00"},
            {"id": "today", "start_date": TODAY, "sort_order": 2},
            {"id": "sorted-1", "start_date": "2026-07-24", "sort_order": 1},
            {"id": "sorted-0", "start_date": "2026-07-01", "sort_order": 0},
        ])
        assert by_key[TODAY] == ["recent", "sorted-0", "sorted-1", "today"]

    def test_today_lists_its_carried_over_tasks_longest_slipping_first(self):
        tasks = [
            {"id": "recent", "start_date": "2026-07-24", "sort_order": 0},
            {"id": "old", "start_date": "2026-07-01", "sort_order": 1},
            {"id": "today", "start_date": TODAY},
            {"id": "done", "start_date": "2026-07-01", "closed_at": "2026-07-02T10:00"},
        ]
        sections = run_core(f"TasksCore.boardBuckets({json.dumps(tasks)}, '{TODAY}')")
        by_key = {s["key"]: s for s in sections}
        assert [t["id"] for t in by_key[TODAY]["carried"]] == ["old", "recent"]
        assert all("carried" not in s or s["key"] == TODAY for s in sections)
        assert run_core(f"[{json.dumps(tasks[1])}, {json.dumps(tasks[2])}, {json.dumps(tasks[3])}]"
                        f".map(t => TasksCore.isCarried(t, '{TODAY}'))") == [True, False, False]

    def test_day_sections_name_their_deadlines_wherever_the_cards_sit(self):
        tasks = [
            {"id": "unplanned", "due_date": "2026-07-28"},
            {"id": "planned-today", "start_date": TODAY, "due_date": "2026-07-28"},
            {"id": "planned-that-day", "start_date": "2026-07-28", "due_date": "2026-07-28"},
            {"id": "due-later", "due_date": "2026-09-01"},
        ]
        sections = run_core(f"TasksCore.boardBuckets({json.dumps(tasks)}, '{TODAY}')")
        due = {s["key"]: [t["id"] for t in s.get("due", [])] for s in sections}
        assert sorted(due["2026-07-28"]) == ["planned-that-day", "planned-today", "unplanned"]
        assert due[TODAY] == []
        # Cards stay where their start date puts them.
        by_key = {s["key"]: [t["id"] for t in s["tasks"]] for s in sections}
        assert sorted(by_key["unplanned"]) == ["due-later", "unplanned"] and by_key[TODAY] == ["planned-today"]
        assert "due-later" not in sum(due.values(), [])

    def test_due_today_without_start_is_today(self):
        by_key = self._by_key([{"id": "1", "title": "x", "due_date": TODAY}])
        assert by_key[TODAY] == ["1"]

    def test_overdue_tasks_stay_where_their_start_puts_them(self):
        by_key = self._by_key([
            {"id": "slipped", "due_date": "2026-07-20", "start_date": "2026-07-18"},
            {"id": "today", "due_date": "2026-07-20", "start_date": TODAY},
            {"id": "accepted", "due_date": "2026-07-20", "start_date": "2026-07-29"},
            {"id": "due-today-later", "due_date": TODAY, "start_date": "2026-07-28"},
        ])
        assert sorted(by_key[TODAY]) == ["slipped", "today"]
        assert by_key["2026-07-29"] == ["accepted"]
        assert by_key["2026-07-28"] == ["due-today-later"]
        assert "overdue" not in by_key

    def test_unplanned_lists_its_overdue_tasks_most_overdue_first(self):
        tasks = [
            {"id": "loose", "sort_order": 0},
            {"id": "due-soon", "due_date": "2026-08-01"},
            {"id": "late", "due_date": "2026-07-20"},
            {"id": "very-late", "due_date": "2026-07-01"},
            {"id": "late-but-started", "due_date": "2026-07-20", "start_date": "2026-07-19"},
        ]
        sections = run_core(f"TasksCore.boardBuckets({json.dumps(tasks)}, '{TODAY}')")
        unplanned = sections[0]
        assert sorted(t["id"] for t in unplanned["tasks"]) == ["due-soon", "late", "loose", "very-late"]
        assert [t["id"] for t in unplanned["overdue"]] == ["very-late", "late"]

    def test_every_section_is_droppable(self):
        tasks = [
            {"id": "3", "title": "carried", "start_date": "2026-07-01"},
            {"id": "4", "title": "nothing"},
            {"id": "5", "title": "later", "start_date": "2026-09-01"},
        ]
        sections = run_core(f"TasksCore.boardBuckets({json.dumps(tasks)}, '{TODAY}')")
        assert all(s["droppable"] for s in sections)

    def test_seven_day_sections_always_present(self):
        sections = run_core(f"TasksCore.boardBuckets([], '{TODAY}')")
        day_sections = [s for s in sections if s["date"]]
        assert len(day_sections) == 7
        assert day_sections[0]["key"] == TODAY
        assert day_sections[0]["label"] == "Today"
        assert day_sections[1]["label"] == "Tomorrow"

    def test_days_and_later_follow_open_order(self):
        # Days and Later list tasks in Open's order: Unsorted
        # newest first, then Sorted.
        later = "2026-09-01"
        by_key = self._by_key([
            {"id": "t-sorted1", "start_date": TODAY, "sort_order": 1},
            {"id": "t-sorted0", "start_date": TODAY, "sort_order": 0},
            {"id": "t-old", "start_date": TODAY, "created_at": "2026-07-20T09:00"},
            {"id": "t-new", "start_date": TODAY, "created_at": "2026-07-25T09:00"},
            {"id": "m-sorted", "start_date": "2026-07-28", "sort_order": 0},
            {"id": "m-new", "start_date": "2026-07-28", "created_at": "2026-07-25T09:00"},
            {"id": "l-sorted", "start_date": later, "sort_order": 0},
            {"id": "l-new", "start_date": "2026-10-01", "created_at": "2026-07-25T09:00"},
        ])
        assert by_key[TODAY] == ["t-new", "t-old", "t-sorted0", "t-sorted1"]
        assert by_key["2026-07-28"] == ["m-new", "m-sorted"]
        assert by_key["later"] == ["l-new", "l-sorted"]

    def test_unplanned_is_in_open_order_its_overdue_by_deadline(self):
        tasks = [
            {"id": "sorted", "sort_order": 0, "due_date": "2026-07-20"},
            {"id": "unsorted", "created_at": "2026-07-25T09:00"},
            {"id": "deadline", "due_date": "2026-07-10", "sort_order": 5},
        ]
        assert self._by_key(tasks)["unplanned"] == ["unsorted", "sorted", "deadline"]
        sections = run_core(f"TasksCore.boardBuckets({json.dumps(tasks)}, '{TODAY}')")
        unplanned = next(s for s in sections if s["key"] == "unplanned")
        assert [t["id"] for t in unplanned["overdue"]] == ["deadline", "sorted"]

    def test_empty_later_and_unplanned_still_offered_as_drop_targets(self):
        # Regression: they used to be omitted when empty, so once every task
        # was planned there was nowhere to drag one back to "unplanned".
        sections = run_core(f"TasksCore.boardBuckets([], '{TODAY}')")
        by_key = {s["key"]: s for s in sections}
        assert by_key["later"]["tasks"] == [] and by_key["later"]["droppable"]
        assert by_key["unplanned"]["tasks"] == [] and by_key["unplanned"]["droppable"]
        assert by_key["unplanned"]["label"] == "Unplanned"
        keys = [s["key"] for s in sections]
        assert keys[0] == "unplanned" and keys[-1] == "later"


class TestFilterField:
    """The tasks' single filter field: text plus #tag words."""

    @pytest.mark.parametrize("q,expected", [
        ("", {"text": "", "tagGroups": [], "excludeTags": [], "importance": ""}),
        ("fix bug", {"text": "fix bug", "tagGroups": [], "excludeTags": [], "importance": ""}),
        ("#Work", {"text": "", "tagGroups": [["work"]], "excludeTags": [], "importance": ""}),
        ("fix  #work #home bug", {"text": "fix bug", "tagGroups": [["work"], ["home"]], "excludeTags": [], "importance": ""}),
        ("#a|b", {"text": "", "tagGroups": [["a", "b"]], "excludeTags": [], "importance": ""}),
        ("#a|#b", {"text": "", "tagGroups": [["a", "b"]], "excludeTags": [], "importance": ""}),
        ("#", {"text": "", "tagGroups": [], "excludeTags": [], "importance": ""}),            # a bare '#' while typing
        ("#work -#Mary", {"text": "", "tagGroups": [["work"]], "excludeTags": ["mary"], "importance": ""}),
        ("-#a|b -#c", {"text": "", "tagGroups": [], "excludeTags": ["a", "b", "c"], "importance": ""}),
        ("-#", {"text": "", "tagGroups": [], "excludeTags": [], "importance": ""}),           # a bare '-#' while typing
        ("pre-fix", {"text": "pre-fix", "tagGroups": [], "excludeTags": [], "importance": ""}),
        ("fix !high #work", {"text": "fix", "tagGroups": [["work"]], "excludeTags": [], "importance": "high"}),
        ("! !low", {"text": "", "tagGroups": [], "excludeTags": [], "importance": "low"}),      # the last one counts
        ("wow!", {"text": "wow!", "tagGroups": [], "excludeTags": [], "importance": ""}),
    ])
    def test_parse(self, q, expected):
        assert run_core(f"TasksCore.parseFilter({json.dumps(q)})") == {
            **expected, "assigneeGroups": [], "excludeAssignees": [], "listGroups": [], "excludeLists": [],
            "fromGroups": [], "excludeFrom": [], "dates": [], "updated": False, "following": False}

    @pytest.mark.parametrize("chips,text,tag,expected", [
        ([], "", "home", (["#home"], "")),
        (["#work", "list:shop"], "fix  it", "home", (["#work", "list:shop", "#home"], "fix  it")),
        (["#Home"], "", "home", None),                                  # required already
        ([], "fix #home", "Home", None),                                # typed, no chip yet
        (["#home|work"], "", "home", (["#home|work", "#home"], "")),    # either: not required
        (["#home|HOME"], "", "home", None),
        (["-#home"], "", "home", (["#home"], "")),
        (["-#Home|work|later"], "", "home", (["-#work|later", "#home"], "")),
        ([], "fix -#home it", "home", (["#home"], "fix it")),
        (["#home", "-#home"], "", "home", (["#home"], "")),
        (["-#homes"], "", "home", (["-#homes", "#home"], "")),
        ([], "", "a|b", (["#a\\|b"], "")),
        (["#a\\|b"], "", "a|b", None),
        (["-#a\\|b|c"], "", "a|b", (["-#c", "#a\\|b"], "")),
        (["-#a\\|b"], "", "a", (["-#a\\|b", "#a"], "")),
    ])
    def test_a_filter_made_to_require_a_tag(self, chips, text, tag, expected):
        """What a click on a card's tag makes of the filter (requireTag)."""
        got = run_core(f"TasksCore.requireTag({json.dumps(chips)}, {json.dumps(text)}, {json.dumps(tag)})")
        assert got == (expected and {"chips": expected[0], "text": expected[1]})

    def test_is_following_keeps_what_the_user_follows(self):
        """is:following: the tasks whose followers name the user."""
        got = run_core("""(() => {
          const f = TasksCore.parseFilter('is:following', {me: 'anna', users: new Set(['anna', 'bob'])});
          const tasks = [{id: 'a', followers: ['bob', 'anna']}, {id: 'b', followers: ['bob']}, {id: 'c'}];
          return [f.following, TasksCore.filterActive(f), tasks.filter(t => TasksCore.matchesFilter(t, f)).map(t => t.id),
                  tasks.filter(t => TasksCore.matchesFilter(t, TasksCore.parseFilter('is:following'))).length];
        })()""")
        assert got == [True, True, ["a"], 0]

    @pytest.mark.parametrize("q,groups,excluded,text", [
        ("list:Shop", [["shop"]], [], ""),
        ("list:shop|work -list:old fix", [["shop", "work"]], ["old"], "fix"),
        ("list:shared/gifts", [["shared/gifts"]], [], ""),  # shared/ is no space: an address no list has
        ("list:Dev/Todo", [["dev/todo"]], [], ""),       # a space's list by its address
        ("list:main/shop", [["shop"]], [], ""),          # the main space's, as a plain name where there is no page
        ("list: -list:", [], [], "list: -list:"),        # a bare word while typing is text
        ("#list:x", [], [], ""),                         # a tag, whatever it is called
    ])
    def test_parse_list_words(self, q, groups, excluded, text):
        f = run_core(f"TasksCore.parseFilter({json.dumps(q)})")
        assert (f["listGroups"], f["excludeLists"], f["text"]) == (groups, excluded, text)

    def test_a_plain_name_is_the_list_of_the_embeds_space(self):
        """In an embed a plain name is the list of its page's space, main/
        the main space's; the Inbox is in no list wherever it is read."""
        f = run_core("TasksCore.parseFilter('list:todo|main/shop|ops/x -list:inbox', undefined, 'dev')")
        assert (f["listGroups"], f["excludeLists"]) == ([["dev/todo", "shop", "ops/x"]], ["inbox"])

    @pytest.mark.parametrize("raw,q", [
        ("", ""), ("work", "#work"), ("a, b", "#a #b"), ("a|b", "#a|b"),
        ("work,-mary", "#work -#mary"),
    ])
    def test_tag_param_to_query(self, raw, q):
        # [[tasks: tag=…]] keeps its old syntax: comma = all, pipe = any.
        assert run_core(f"TasksCore.tagParamToQuery({json.dumps(raw)})") == q


class TestTagMatchScore:
    def test_prefix_beats_substring_beats_subsequence(self):
        assert run_core("TasksCore.tagMatchScore('wo', 'work')") == 2
        assert run_core("TasksCore.tagMatchScore('or', 'work')") == 1
        assert run_core("TasksCore.tagMatchScore('wk', 'work')") == 0
        assert run_core("TasksCore.tagMatchScore('xyz', 'work')") == -1


def quick(title: str) -> dict:
    return run_core(f"TasksCore.parseQuickAdd({json.dumps(title)}, {json.dumps(TODAY)})")


class TestQuickAdd:
    # TODAY (2026-07-26) is a Sunday.

    def test_full_example(self):
        q = quick("Call Bob tomorrow #work due:fri")
        assert q == {"title": "Call Bob", "start_date": "2026-07-27",
                     "due_date": "2026-07-31", "tags": ["work"], "importance": "", "assignee": "", "found": True}

    @pytest.mark.parametrize("title,importance,rest", [
        ("Call Bob !", "high", "Call Bob"), ("Call Bob !high", "high", "Call Bob"), ("Call Bob !LOW", "low", "Call Bob"),
        ("Call Bob ! tomorrow #work", "high", "Call Bob"), ("Call Bob tomorrow !low", "low", "Call Bob"),
        ("Call Bob!", "", "Call Bob!"), ("Wow !!", "", "Wow !!"), ("Fix !important bug", "", "Fix !important bug"),
        ("!", "", "!"),                        # a title is never only shorthand
    ])
    def test_importance(self, title, importance, rest):
        q = quick(title)
        assert (q["importance"], q["title"]) == (importance, rest)

    @pytest.mark.parametrize("word,expected", [
        ("today", "2026-07-26"), ("tomorrow", "2026-07-27"), ("tmrw", "2026-07-27"),
        ("mon", "2026-07-27"), ("friday", "2026-07-31"), ("thurs", "2026-07-30"),
        ("sun", "2026-08-02"),          # a weekday is the next one, never today
        ("+3", "2026-07-29"), ("+3d", "2026-07-29"), ("+2w", "2026-08-09"),
        ("2026-10-03", "2026-10-03"),
    ])
    def test_start_words(self, word, expected):
        assert quick(f"Do it {word}")["start_date"] == expected

    def test_only_trailing_words_count(self):
        # A date word inside the sentence is text.
        assert quick("Read about the monday effect")["found"] is False
        q = quick("Plan monday meeting fri")
        assert q["title"] == "Plan monday meeting" and q["start_date"] == "2026-07-31"

    def test_numeric_hash_is_not_a_tag(self):
        assert quick("Fix #3")["found"] is False
        assert quick("Fix #3 #bugs")["title"] == "Fix #3"

    def test_invalid_date_stays_text(self):
        assert quick("Pay rent due:2026-02-31")["found"] is False
        assert quick("Pay rent due:someday")["found"] is False

    def test_never_leaves_an_empty_title(self):
        assert quick("tomorrow")["title"] == "tomorrow"
        assert quick("#work fri")["title"] == "#work"

    def test_tags_deduplicated_and_lowercased(self):
        assert quick("Buy milk #Home #home #shop")["tags"] == ["home", "shop"]

    def test_second_start_word_stays_in_title(self):
        q = quick("Meet tomorrow fri")
        assert q["title"] == "Meet tomorrow" and q["start_date"] == "2026-07-31"


class TestTagRanking:
    COUNTS = {"work": 5, "workout": 1, "wood": 9, "at-work": 2, "web": 3}

    def rank(self, partial, counts=None, limit=8, used=()):
        return run_core(f"TasksCore.rankTags({json.dumps(partial)}, {json.dumps(counts or self.COUNTS)}, {{ used: {json.dumps(used)}, limit: {limit} }})")

    def test_prefix_before_substring_most_used_first(self):
        assert self.rank("wo") == ["wood", "work", "workout", "at-work"]

    def test_exact_match_first_even_if_rarer(self):
        assert self.rank("work", {"work": 1, "workshop": 9}) == ["work", "workshop"]

    def test_case_insensitive(self):
        assert self.rank("WO", {"Work": 2, "wood": 1}) == ["Work", "wood"]

    def test_empty_partial_lists_most_used(self):
        assert self.rank("", limit=3) == ["wood", "work", "web"]

    def test_a_used_one_is_left_out_unless_typed_whole(self):
        for partial, offered in (("wor", ["workshop"]), ("WORK", ["Work", "workshop"]), ("", ["workshop"])):
            assert self.rank(partial, {"Work": 5, "workshop": 1}, used=["work"]) == offered, partial

    def test_no_match(self):
        assert self.rank("xyz") == []

    def test_tag_counts(self):
        tasks = [{"tags": ["a", "b"]}, {"tags": ["a"]}, {}]
        assert run_core(f"TasksCore.tagCounts({json.dumps(tasks)})") == {"a": 2, "b": 1}


class TestBulkTags:
    def test_selection_tags_count_tasks_case_ignored(self):
        tasks = [{"tags": ["Work", "b"]}, {"tags": ["work", "a", "WORK"]}, {"tags": ["b"]}, {}]
        assert run_core(f"TasksCore.selectionTags({json.dumps(tasks)})") == [
            {"tag": "b", "count": 2}, {"tag": "Work", "count": 2}, {"tag": "a", "count": 1}]

    def change(self, states, added=()):
        return run_core(f"TasksCore.bulkTagChange({json.dumps(states)}, {json.dumps(list(added))})")

    def test_all_adds_none_removes_some_stays(self):
        assert self.change({"a": "all", "b": "none", "c": "some"}, ["new"]) == {
            "add": ["a", "new"], "remove": ["b"]}

    def test_typed_tag_set_to_none_goes(self):
        assert self.change({"a": "none"}, ["A", "x", "X"]) == {"add": ["x"], "remove": ["a"]}

    def test_nothing_changed(self):
        assert self.change({"a": "some"}) == {"add": [], "remove": []}


class TestTagChanges:
    """What an existing task's tags are written by: the change, never the list."""

    @pytest.mark.parametrize("before, after, change", [
        (["a", "b"], ["a", "b"], {}),
        (["a", "b"], ["b", "a"], {}),                    # an order is no change
        (["a", "work"], ["Work", "a"], {"add_tags": ["Work"], "remove_tags": ["work"]}),   # spelled anew
        (["work"], ["work", "Work"], {}),                # the first counts
        (None, [], {}),
        (["a"], ["a", "new", "NEW"], {"add_tags": ["new"]}),
        (["a", "B"], ["a"], {"remove_tags": ["B"]}),
        (["a", "b"], ["c"], {"add_tags": ["c"], "remove_tags": ["a", "b"]}),
    ])
    def test_between_two_lists(self, before, after, change):
        assert run_core(f"TasksCore.tagsChange({json.dumps(before)}, {json.dumps(after)})") == change


class TestSanitizeTagInput:
    def clean(self, value, caret=None, lst=True):
        return run_core(f"TasksCore.sanitizeTagInput({json.dumps(value)}, {json.dumps(caret)}, {json.dumps(lst)})")

    @pytest.mark.parametrize("value,expected", [
        ("local ", "local-"),            # a space inside a tag is a hyphen at once
        ("local llm", "local-llm"),
        (" a", "a"),                     # no leading space
        ("work,", "work, "),             # a comma brings its one space
        ("work,  home", "work, home"),
        ("work ,home", "work, home"),    # a finished tag loses a trailing "-"
        ("a b, c  d, e", "a-b, c-d, e"),
    ])
    def test_list_field(self, value, expected):
        assert self.clean(value)["value"] == expected

    def test_single_tag_field(self):
        assert self.clean("local llm", lst=False)["value"] == "local-llm"
        assert self.clean("a, b", lst=False)["value"] == "a,-b"   # no list: comma is just a char

    def test_caret_follows_the_edit(self):
        # Typing "," between a and b: the caret lands before b, after the new space.
        assert self.clean("a,b", caret=2) == {"value": "a, b", "caret": 3}
        assert self.clean("local llm", caret=5) == {"value": "local-llm", "caret": 5}


class TestManualOrder:
    def _place(self, old, shown, moved):
        return run_core(f"TasksCore.placeInOrder({json.dumps(old)}, {json.dumps(shown)}, {json.dumps(moved)})")

    def test_moved_task_goes_after_the_visible_one_above_hidden_ones_stay(self):
        assert self._place(list("ahbc"), list("acb"), ["c"]) == list("achb")

    def test_moved_task_first_goes_before_the_one_below(self):
        assert self._place(list("ahbc"), list("cab"), ["c"]) == list("cahb")

    def test_every_section_is_ordered(self):
        tasks = [{"id": "c", "title": "C", "start_date": "2026-07-20"}]
        sections = run_core(f"TasksCore.boardBuckets({json.dumps(tasks)}, '{TODAY}')")
        assert all(s.get("ordered") for s in sections)

    def test_by_deadline_nearest_first_then_open_order_undated_last(self):
        tasks = [
            {"id": "none-new", "created_at": "2026-07-02"},
            {"id": "fri", "due_date": "2026-07-31", "sort_order": 0},
            {"id": "tue-b", "due_date": "2026-07-28", "sort_order": 2},
            {"id": "tue-a", "due_date": "2026-07-28", "sort_order": 1},
            {"id": "none-sorted", "sort_order": 0},
        ]
        assert run_core(f"{json.dumps(tasks)}.sort(TasksCore.byDeadline).map(t => t.id)") == [
            "tue-a", "tue-b", "fri", "none-new", "none-sorted"]

    def test_by_created_newest_first(self):
        tasks = [
            {"id": "a", "created_at": "2026-07-01T09:00:00"},
            {"id": "c", "created_at": "2026-07-03T09:00:00"},
            {"id": "b", "created_at": "2026-07-02T09:00:00"},
        ]
        assert run_core(f"{json.dumps(tasks)}.sort(TasksCore.byCreated).map(t => t.id)") == ["c", "b", "a"]

    def test_board_sort_sorts_every_section_and_none_is_ordered(self):
        today = "2026-07-27"
        tasks = [
            {"id": "d-old", "start_date": today, "created_at": "2026-07-01", "sort_order": 0},
            {"id": "d-new", "start_date": today, "created_at": "2026-07-05", "sort_order": 1, "due_date": "2026-07-29"},
            {"id": "u-old", "created_at": "2026-07-01", "due_date": "2026-07-28"},
            {"id": "u-new", "created_at": "2026-07-05"},
        ]
        for sort, today_ids, unplanned_ids in (
                (None, ["d-old", "d-new"], ["u-new", "u-old"]),
                ("due", ["d-new", "d-old"], ["u-old", "u-new"]),
                ("created", ["d-new", "d-old"], ["u-new", "u-old"])):
            sections = run_core(f"TasksCore.boardBuckets({json.dumps(tasks)}, {json.dumps(today)}, {json.dumps(sort)})"
                                ".map(s => ({key: s.key, ordered: !!s.ordered, ids: s.tasks.map(t => t.id)}))")
            by_key = {s["key"]: s for s in sections}
            assert by_key[today]["ids"] == today_ids
            assert by_key["unplanned"]["ids"] == unplanned_ids
            assert by_key[today]["ordered"] is (sort is None)


class TestTasksInView:
    """What a tab shows: the tasks of its kind that pass the filter."""

    TASKS = [
        {"id": "started", "title": "Started", "tags": ["home"], "start_date": "2026-07-20"},
        {"id": "later", "title": "Later", "tags": ["work"], "start_date": "2026-08-01"},
        {"id": "due", "title": "Due today", "tags": ["work"], "due_date": TODAY},
        {"id": "plain", "title": "No dates", "tags": []},
        {"id": "done", "title": "Done", "tags": ["work"], "start_date": "2026-07-01", "closed_at": "2026-07-02T10:00:00"},
    ]

    def ids(self, view, query=""):
        return run_core(f"TasksCore.tasksInView({json.dumps(self.TASKS)}, TasksCore.parseFilter({json.dumps(query)}), "
                        f"'{view}').map(t => t.id)")

    def tab(self, words, query=""):
        """A filter tab of words: view 'open' with them as its own filter."""
        return run_core(f"TasksCore.tasksInView({json.dumps(self.TASKS)}, TasksCore.parseFilter({json.dumps(query)}), "
                        f"'open', TasksCore.parseFilter({json.dumps(words)}, null, '', '{TODAY}')).map(t => t.id)")

    def test_the_default_first_tab_is_what_is_available_now(self):
        assert self.tab("by:today") == ["started", "due"]

    def test_a_view_of_no_tab_shows_every_open_task(self):
        """The view focus was Today's until 2026-12: no view of its own now."""
        assert self.ids("focus") == self.ids("open")

    def test_open_and_the_plan_board_show_every_open_task(self):
        assert self.ids("open") == self.ids("plan") == ["started", "later", "due", "plain"]

    def test_a_filter_tab_is_open_with_its_words_and_the_fields(self):
        """A filter tab: the Open tab's tasks that pass its own words and the
        filter field's both."""
        tab = self.tab
        assert tab("by:today", "#work") == ["due"]
        assert tab("#work") == ["later", "due"]
        assert tab("") == self.ids("open")

    def test_completed_shows_only_the_completed(self):
        assert self.ids("closed") == ["done"]

    def test_updates_shows_every_task_it_holds_the_closed_too(self):
        # Updates (a view of its own): what it holds is the news, whatever a task's dates or state.
        assert self.ids("updates") == ["started", "later", "due", "plain", "done"]
        assert self.ids("updates", "#work") == ["later", "due", "done"]

    def test_the_filter_takes_an_importance(self):
        tasks = [{"id": "a", "importance": "high"}, {"id": "b"}, {"id": "c", "importance": "low", "tags": ["work"]}]
        ids = lambda q: run_core(f"TasksCore.tasksInView({json.dumps(tasks)}, TasksCore.parseFilter({json.dumps(q)}), "
                                 f"'open').map(t => t.id)")
        assert ids("!high") == ids("!") == ["a"] and ids("!low") == ["c"] and ids("") == ["a", "b", "c"]
        assert ids("!low #work") == ["c"] and ids("!high #work") == []
        assert ids("!x") == []                  # any other word is text to find

    def test_closed_leaves_the_date_words_to_the_server(self):
        """Closed shows the page the server filtered on the wiki's today
        (GET /api/tasks/closed): its date words aren't read again on the
        browser's, which may be another day; its other words still are."""
        tasks = [{"id": "done", "tags": ["work"], "due_date": "2026-07-27", "closed_at": "2026-07-27T10:00:00"},
                 {"id": "open", "due_date": "2026-07-27"}]
        ids = lambda q, view: run_core(f"TasksCore.tasksInView({json.dumps(tasks)}, TasksCore.parseFilter({json.dumps(q)}, null, '', '{TODAY}'), "
                                       f"'{view}').map(t => t.id)")
        assert ids("due:today", "closed") == ["done"] and ids("due:today", "open") == []
        assert ids("due:today #home", "closed") == []

    def test_the_filter_narrows_every_tab(self):
        assert self.ids("open", "#work") == ["later", "due"]
        assert self.ids("closed", "#home") == []
        assert self.ids("open", "dates") == ["plain"]


class TestAssignee:
    """With people known, '@' words name a task's assignee: in the filter (@anna,
    @anna|bob, -@anna, @me, @none) and at the end of a new task's title."""

    PEOPLE = "{me: 'alice', users: new Set(['alice', 'bob'])}"
    TASKS = [
        {"id": "a", "title": "Alice's", "assignee": "alice", "tags": ["work"]},
        {"id": "b", "title": "Bob's", "assignee": "bob"},
        {"id": "z", "title": "Zed's", "assignee": "zed"},     # zed can no longer be given tasks
        {"id": "n", "title": "No one's"},
    ]

    def ids(self, query, people=PEOPLE):
        return run_core(f"TasksCore.tasksInView({json.dumps(self.TASKS)}, "
                        f"TasksCore.parseFilter({json.dumps(query)}, {people}), 'open').map(t => t.id)")

    def test_who_is_none_of_a_lists_members_no_longer_has_its_task(self):
        # A list for some (people.members, by the list's ref): the task of
        # someone who is none of its members counts as no one's, and is
        # still found by the name; in any other list it is theirs.
        people = "{me: 'alice', users: new Set(['alice', 'bob']), members: {hiring: ['alice']}}"
        tasks = [{"id": "h", "title": "In hiring", "assignee": "bob", "list": "hiring"},
                 {"id": "a", "title": "Alice's", "assignee": "alice", "list": "hiring"},
                 {"id": "t", "title": "In team", "assignee": "bob", "list": "team"}]
        gone = run_core(f"{json.dumps(tasks)}.map(t => TasksCore.assigneeGone(t, {people}))")
        assert gone == [True, False, False]
        ids = lambda q: run_core(f"TasksCore.tasksInView({json.dumps(tasks)}, TasksCore.parseFilter({json.dumps(q)}, {people}), "
                                 f"'open').map(t => t.id)")
        assert ids("@none") == ["h"] and ids("@bob") == ["h", "t"] and ids("@alice") == ["a"]
        # By person: under Unassigned, not under a name.
        heads = run_core(f"TasksCore.personBuckets({json.dumps(tasks)}, '{TODAY}', '', {people}).map(b => [b.label, b.tasks.map(t => t.id)])")
        assert heads == [["Unassigned", ["h"]], ["You", ["a"]], ["@bob", ["t"]]]
        # Without the lists' members known, and without people known, nobody is gone.
        assert run_core(f"TasksCore.assigneeGone({json.dumps(tasks[0])}, {self.PEOPLE})") is False
        assert run_core(f"TasksCore.assigneeGone({json.dumps(tasks[0])}, undefined)") is False
        # Told no names (as who can't sign in any more), the members alone say it, whoever writes there.
        told_none = "{me: 'alice', users: new Set(), members: {hiring: ['alice']}, writers: {main: {names: []}}}"
        assert run_core(f"{json.dumps(tasks)}.map(t => TasksCore.assigneeGone(t, {told_none}))") == [True, False, False]

    def test_who_reads_a_lists_space_alone_no_longer_has_its_task(self):
        # Who reads a list's space alone (people.writers, by the space: who
        # writes, or who reads alone) sees its tasks and isn't given them: a
        # task given to them counts as no one's, in a list that is everyone's
        # too, and is in nobody's My tasks.
        people = ("{me: 'alice', users: new Set(['alice', 'bob']), members: {'hr/hiring': ['alice', 'bob']}, "
                  "writers: {hr: {names: ['bob'], readers: true}, main: {names: ['bob']}}}")
        tasks = [{"id": "h", "assignee": "bob", "list": "hr/hiring"}, {"id": "a", "assignee": "alice", "list": "hr/hiring"},
                 {"id": "t", "assignee": "alice", "list": "team"}, {"id": "b", "assignee": "bob", "list": "team"},
                 {"id": "o", "assignee": "bob", "list": "ops/x"}]
        assert run_core(f"{json.dumps(tasks)}.map(t => TasksCore.assigneeGone(t, {people}))") == [True, False, True, False, False]
        mine = run_core(f"{json.dumps(tasks)}.filter(t => TasksCore.inMine(t, false, false, {{me: 'alice', people: {people}}})).map(t => t.id)")
        assert mine == ["a"]

    def test_why_a_list_isnt_for_someone_says_no_more_than_is_known(self):
        # The members or the readers named: whether bob reads the space or
        # isn't in it. Only the writers named: that he doesn't write there.
        def why(ref, people):
            return run_core(f"TasksCore.notWriterWhy('{ref}', 'bob', 'The garden', {people})")
        reads, out, either = ("bob only reads the space The garden", "bob isn’t in the space The garden",
                              "bob doesn’t write in the space The garden")
        writers = "writers: {dev: {names: ['alice']}, main: {names: ['alice']}}"
        assert why("dev/x", f"{{members: {{'dev/x': ['alice', 'bob']}}, {writers}}}") == reads
        assert why("dev/x", f"{{members: {{'dev/x': ['alice']}}, {writers}}}") == out
        assert why("dev/x", "{members: {'dev/x': ['alice']}}") == out
        assert why("team", "{writers: {main: {names: ['bob'], readers: true}}}") == reads
        assert why("team", f"{{members: {{'dev/x': ['alice']}}, {writers}}}") == either

    def test_the_filter_reads_the_words(self):
        f = run_core(f"(f => [f.assigneeGroups, f.excludeAssignees, f.tagGroups, f.text])"
                     f"(TasksCore.parseFilter('@Anna @bob|carol -@Dan|eve #work call @', {self.PEOPLE}))")
        assert f == [[["anna"], ["bob", "carol"]], ["dan", "eve"], [["work"]], "call"]

    def test_without_people_an_at_word_is_text(self):
        f = run_core("(f => [f.assigneeGroups, f.excludeAssignees, f.text])(TasksCore.parseFilter('@anna -@bob'))")
        assert f == [[], [], "@anna -@bob"]
        assert run_core("TasksCore.filterActive(TasksCore.parseFilter(''))") is False
        # Known people but no one signed in: no task is @me's, not no one's either.
        assert self.ids("@me", "{me: '', users: new Set(['alice'])}") == []

    def test_an_assignee_filter_counts_as_filtering(self):
        active = lambda q: run_core(f"TasksCore.filterActive(TasksCore.parseFilter({json.dumps(q)}, {self.PEOPLE}))")
        assert active("@me") and active("-@bob") and active("list:shop") and active("-list:shop") and not active("@") and not active("")

    def quick(self, title, people=PEOPLE):
        q = run_core(f"TasksCore.parseQuickAdd({json.dumps(title)}, '{TODAY}', {people})")
        return q["title"], q["assignee"], q["found"]

    def test_quick_add_assigns(self):
        assert self.quick("Call Sam @bob") == ("Call Sam", "bob", True)
        assert self.quick("Call Sam @Bob #work tomorrow") == ("Call Sam", "bob", True)
        assert self.quick("Call Sam @me") == ("Call Sam", "alice", True)
        q = run_core(f"TasksCore.parseQuickAdd('Call Sam #work @bob due:tomorrow', '{TODAY}', {self.PEOPLE})")
        assert (q["tags"], q["assignee"], q["due_date"]) == (["work"], "bob", "2026-07-27")

    def test_quick_add_leaves_what_is_no_user_in_the_title(self):
        for title in ("Mail bob@example.org", "Shop @home", "Call Sam @zed", "Call @bob today's list", "@bob"):
            assert self.quick(title) == (title, "", False), title
        # One name only: a second stays text.
        assert self.quick("Call Sam @alice @bob") == ("Call Sam @alice", "bob", True)

    def test_a_word_is_taken_out_of_a_title(self):
        # What a field changed by hand leaves of the title (dropQuickWord):
        # the word that gave the field, and only that one.
        def drop(title, field, value=""):
            return run_core(f"TasksCore.dropQuickWord({json.dumps(title)}, '{TODAY}', {self.PEOPLE}, "
                            f"{json.dumps(field)}, {json.dumps(value)})")
        full = "Call Sam tomorrow #work @bob due:fri ! #shop"
        assert drop(full, "start_date") == "Call Sam #work @bob due:fri ! #shop"
        assert drop(full, "due_date") == "Call Sam tomorrow #work @bob ! #shop"
        assert drop(full, "assignee") == "Call Sam tomorrow #work due:fri ! #shop"
        assert drop(full, "importance") == "Call Sam tomorrow #work @bob due:fri #shop"
        assert drop(full, "tag", "shop") == "Call Sam tomorrow #work @bob due:fri !"
        assert drop("Buy milk #shop #Shop", "tag", "shop") == "Buy milk"       # each time it is there
        # A word that is no shorthand where it stands is text, and stays.
        assert drop("Meet tomorrow at noon", "start_date") == "Meet tomorrow at noon"
        assert drop("tomorrow", "start_date") == "tomorrow"                     # a title is never only shorthand
        assert drop("Call Sam", "assignee") == "Call Sam"
        # What is left reads as before, without the field.
        q = run_core(f"TasksCore.parseQuickAdd({json.dumps(drop(full, 'start_date'))}, '{TODAY}', {self.PEOPLE})")
        assert (q["title"], q["start_date"], q["due_date"], q["assignee"]) == ("Call Sam", None, "2026-07-31", "bob")

    def test_quick_add_without_people_knows_no_at(self):
        assert self.quick("Call Sam @bob", "undefined") == ("Call Sam @bob", "", False)
        assert self.quick("Call Sam @me", "{me: 'me', users: new Set(['alice'])}") == ("Call Sam @me", "", False)


def test_is_updated_goes_by_the_news_the_server_sent():
    """A task's news comes with it (news: CardNews in
    go/internal/tasklogic/tasklogic.go); the browser works out none itself."""
    comment = {"at": "2026-07-25T10:00", "by": "bob", "text": "x"}
    tasks = [{"id": "a", "news": {"kind": "comment", "by": "bob", "at": "2026-07-25T10:00", "said": "bob commented"}},
             {"id": "b", "created_by": "anna", "comments": [comment]}]
    people = "{me: 'anna', listSince: () => '', users: new Set(['anna', 'bob'])}"
    assert run_core(f"{json.dumps(tasks)}.filter(t => TasksCore.matchesFilter(t, "
                    f"TasksCore.parseFilter('is:updated', {people}))).map(t => t.id)") == ["a"]


class TestOrderMoves:
    """orderMoves: what a reorder tells the server: each moved task with the
    task now before it and the next one after it that didn't move."""

    def test_a_task_between_two(self):
        assert run_core("TasksCore.orderMoves(['a', 'd', 'b', 'c'], ['d'])") == [{"id": "d", "after": "a", "before": "b"}]

    def test_first_and_last(self):
        assert run_core("TasksCore.orderMoves(['d', 'a', 'b'], ['d'])") == [{"id": "d", "after": None, "before": "a"}]
        assert run_core("TasksCore.orderMoves(['a', 'b', 'd'], ['d'])") == [{"id": "d", "after": "b", "before": None}]

    def test_several_together_each_after_the_one_before_it(self):
        assert run_core("TasksCore.orderMoves(['a', 'x', 'y', 'b'], ['y', 'x'])") == [
            {"id": "x", "after": "a", "before": "b"}, {"id": "y", "after": "x", "before": "b"}]

    def test_one_no_longer_in_the_order_is_no_move(self):
        assert run_core("TasksCore.orderMoves(['a', 'b'], ['gone'])") == []


class TestOrderCases:
    """openOrder: the manual order over several spaces, space by space, case
    by case; the server's rule (OpenOrder in go/internal/tasksyntax/tasks.go) runs
    through the same cases (go/testdata/order_cases.json)."""

    CASES = json.loads((CORE.parent.parent / "go" / "testdata" / "order_cases.json").read_text(encoding="utf-8"))

    def test_the_cases_the_server_has(self):
        got = run_core(f"{json.dumps(self.CASES)}.map(c => [...c.tasks].sort(TasksCore.openOrder(c.spaces)).map(t => t.id))")
        wrong = [(c["name"], g) for c, g in zip(self.CASES, got) if g != c["want"]]
        assert not wrong and len(got) >= 8

    def test_a_task_is_in_the_space_its_json_says(self):
        assert run_core("[{}, {private: true}, {space: 'dev'}, {space: 'dev', private: true}].map(TasksCore.spaceOf)") == ["", "~", "dev", "~"]

    def test_the_board_groups_order_by_the_views_order(self):
        """A board's sections (days, people, lists) keep their groups, and in
        each the tasks are in the order the view gives (openOrder)."""
        tasks = [{"id": "dev", "sort_order": -9, "space": "dev"}, {"id": "main", "sort_order": 5}]
        order = "TasksCore.openOrder(['dev'])"
        unplanned = run_core(f"TasksCore.boardBuckets({json.dumps(tasks)}, '{TODAY}', '', {{}}, {order}).find(s => s.key === 'unplanned').tasks.map(t => t.id)")
        assert unplanned == ["main", "dev"]
        people = run_core(f"TasksCore.personBuckets({json.dumps(tasks)}, '{TODAY}', '', {{me: 'anna', users: new Set()}}, {order})[0].tasks.map(t => t.id)")
        assert people == ["main", "dev"]
        lists = run_core(f"TasksCore.listBuckets({json.dumps(tasks)}, '{TODAY}', '', [], () => '', {order})[0].tasks.map(t => t.id)")
        assert lists == ["main", "dev"]


class TestMyTasks:
    """inMine: My tasks' rule, case by case; the server's rule (inMine in
    go/internal/tasksyntax/tasklists.go) runs through the same cases (go/testdata/mine_cases.json)."""

    CASES = json.loads((CORE.parent.parent / "go" / "testdata" / "mine_cases.json").read_text(encoding="utf-8"))

    def test_the_cases_the_server_has(self):
        # anna asks.
        got = run_core(
            f"{json.dumps(self.CASES)}.map(c => TasksCore.inMine(c.task, c.out, !!c.unassigned, "
            "{ me: 'anna', people: { me: 'anna', users: new Set(['anna', 'bob']) } }))")
        wrong = [c["name"] for c, g in zip(self.CASES, got) if g != c["want"]]
        assert not wrong and len(got) >= 10

    def test_its_orders_cases_the_server_has(self):
        """mineOrder, and withoutUnplaced after a move: MineOrderOf and
        MineOrderMoved run through the same cases, but for the one of two
        tasks of one id, which the browser knows by two names."""
        cases = [c for c in json.loads((CORE.parent.parent / "go" / "testdata" / "mineorder_cases.json").read_text(encoding="utf-8"))
                 if len({t["id"] for t in c["tasks"]}) == len(c["tasks"])]
        got = run_core(
            "(() => { const people = { me: 'anna', users: new Set(['anna', 'bob']) };"
            f"return {json.dumps(cases)}.map(c => {{"
            "  const at = t => { const i = c.saved.indexOf(t.id); return i < 0 ? null : i; };"
            "  const ids = [...c.tasks].reverse().sort(TasksCore.mineOrder(c.saved ? at : null, people, [])).map(t => t.id);"
            "  const unplaced = new Set(c.tasks.filter(t => TasksCore.mineUnplaced(t, c.saved ? at(t) : null, people)).map(t => t.id));"
            "  return [ids, c.moved ? TasksCore.withoutUnplaced(TasksCore.placeInOrder(ids, c.shown, [c.moved]), unplaced, [c.moved]) : null]; }); })()")
        wrong = [(c["name"], g) for c, g in zip(cases, got) if g != [c["want"], c.get("saves")]]
        assert not wrong and len(got) >= 9


class TestGroups:
    """The Open tab By person and By list (personBuckets, listBuckets)."""

    PEOPLE = "{me: 'alice', users: new Set(['alice', 'bob'])}"

    def task(self, title, **fields):
        return {"id": title, "title": title, "sort_order": None, "created_at": "2026-07-01T10:00:00", **fields}

    def test_by_person(self):
        tasks = [self.task("bobs", assignee="bob"), self.task("mine", assignee="alice"),
                 self.task("private", private=True), self.task("free"),
                 self.task("former", assignee="dan"), self.task("late", assignee="bob", due_date="2026-07-01")]
        got = run_core(f"TasksCore.personBuckets({json.dumps(tasks)}, '{TODAY}', '', {self.PEOPLE})"
                       ".map(s => [s.key, s.label, s.person, s.tasks.map(t => t.id).sort(), s.overdue.map(t => t.id), s.ordered])")
        assert got == [["p:", "Unassigned", "", ["former", "free"], [], True],
                       ["p:alice", "You", "alice", ["mine", "private"], [], True],
                       ["p:bob", "@bob", "bob", ["bobs", "late"], ["late"], True]]

    def test_by_person_always_has_unassigned_and_you(self):
        got = run_core(f"TasksCore.personBuckets([], '{TODAY}', 'due', {self.PEOPLE}).map(s => [s.label, s.ordered])")
        assert got == [["Unassigned", False], ["You", False]]

    def test_by_list(self):
        tasks = [self.task("a", list="shop"), self.task("b"), self.task("c", list="team"), self.task("d", list="gone")]
        lists = [{"ref": "diary", "label": "diary"}, {"ref": "team", "label": "team"}, {"ref": "shop", "label": "shop"}]
        got = run_core(f"TasksCore.listBuckets({json.dumps(tasks)}, '{TODAY}', '', {json.dumps(lists)}, "
                       "t => ['shop', 'team'].includes(t.list) ? t.list : null)"
                       ".map(s => [s.key, s.label, s.list, s.tasks.map(t => t.id).sort()])")
        # The Inbox first, with what is in no list the user sees; then the lists with tasks, as given.
        assert got == [["l:", "Inbox", "", ["b", "d"]], ["l:team", "team", "team", ["c"]], ["l:shop", "shop", "shop", ["a"]]]

    def test_by_list_unknown_list(self):
        """A list the page doesn't know (renamed or made since it was drawn)
        is a section of its own, named as the task names it, after the known
        ones and taking no drop; only a task in no list is in the Inbox."""
        tasks = [self.task("a", list="shop"), self.task("b"), self.task("c", list="team/renamed"), self.task("d", list="new")]
        lists = [{"ref": "shop", "label": "shop"}]
        got = run_core(f"TasksCore.listBuckets({json.dumps(tasks)}, '{TODAY}', '', {json.dumps(lists)}, t => t.list || '')"
                       ".map(s => [s.key, s.label, s.list, s.droppable, s.tasks.map(t => t.id)])")
        assert got == [["l:", "Inbox", "", True, ["b"]], ["l:shop", "shop", "shop", True, ["a"]],
                       ["l:new", "new", "new", False, ["d"]], ["l:team/renamed", "team / renamed", "team/renamed", False, ["c"]]]

    def test_by_list_unknown_lists_of_one_name(self):
        """Two unknown lists of one name in different spaces read apart, by
        their space; labelOf names them as the page does (its listLabel)."""
        tasks = [self.task("a", list="recipes/todo"), self.task("b", list="garden/todo")]
        got = run_core(f"TasksCore.listBuckets({json.dumps(tasks)}, '{TODAY}', '', [], t => t.list).map(s => s.label)")
        assert got == ["Inbox", "garden / todo", "recipes / todo"]
        got = run_core(f"TasksCore.listBuckets({json.dumps(tasks)}, '{TODAY}', '', [], t => t.list, undefined, r => r.toUpperCase()).map(s => s.label)")
        assert got == ["Inbox", "GARDEN/TODO", "RECIPES/TODO"]


class TestWriterCases:
    """Who can have a task, case by case: the cases the server answers too
    (WritesIn and AssigneeGone; TestWriterCases in
    go/internal/web/writercases_test.go; go/testdata/writer_cases.json). The
    browser is asked with exactly what the server tells the page of people in
    that wiki (told), which that test writes. Where the browser answers
    otherwise than the server, an answer has the browser's own (page: can,
    has or both; the case's page_because says why)."""

    CASES = json.loads((CORE.parent.parent / "go" / "testdata" / "writer_cases.json").read_text(encoding="utf-8"))
    WHY = {"reads": "only reads the space", "not in it": "isn’t in the space", "either": "doesn’t write in the space"}

    def test_the_cases_the_server_has(self):
        # can: whom the page offers: of the list's members, else of the users
        # it is told, who writes there (assignableIn in public/tasks.js).
        got = run_core(f"""{json.dumps(self.CASES)}.map(c => {{
            const people = {{ ...c.told, users: new Set(c.told.users) }};
            return c.answers.map(({{ list, who }}) => ({{
              can: (people.members[list] || c.told.users).includes(who) && TasksCore.writesIn(list, who, people),
              has: !TasksCore.assigneeGone({{ list, assignee: who }}, people),
              why: TasksCore.notWriterWhy(list, who, 'The orchard', people),
            }}));
          }})""")
        wrong, asked = [], 0
        for case, answers in zip(self.CASES, got, strict=True):
            for want, answer in zip(case["answers"], answers, strict=True):
                asked += 1
                where = (case["name"], want["list"], want["who"])
                page = want.get("page", {})
                assert not page or case["page_because"] and all(want[what] != own for what, own in page.items()), where
                wrong += [(*where, what, answer[what]) for what in ("can", "has") if answer[what] != page.get(what, want[what])]
                if "why" in want and answer["why"] != f"{want['who']} {self.WHY[want['why']]} The orchard":
                    wrong.append((*where, "why", answer["why"]))
        assert not wrong and asked > 40


class TestFilterCases:
    """The filter, case by case: the cases the server's filter runs through
    too (parseTaskFilter and matches in go/internal/tasks/tasksyntax.go, TestFilterCases;
    go/testdata/filter_cases.json). anna asks, in a wiki with anna and bob;
    a task's list is its address, home the space a plain name is read in,
    and today the day the date words are read on."""

    CASES = json.loads((CORE.parent.parent / "go" / "testdata" / "filter_cases.json").read_text(encoding="utf-8"))
    PEOPLE = "{me: 'anna', users: new Set(['anna', 'bob'])}"

    def test_the_cases_the_server_has(self):
        got = run_core(f"{json.dumps(self.CASES)}.map(c => TasksCore.matchesFilter(c.task, TasksCore.parseFilter(c.q, {self.PEOPLE}, c.home || '', c.today)))")
        wrong = [(c["name"], c["q"], g) for c, g in zip(self.CASES, got) if g != c["want"]]
        assert not wrong and len(got) > 40

    def test_the_cases_as_the_closed_view_sends_them(self):
        """What the Closed view sends of a case's filter (filterAddresses,
        read where there is no page) finds what the filter does in its space."""
        got = run_core(f"{json.dumps(self.CASES)}.map(c => TasksCore.matchesFilter(c.task, "
                       f"TasksCore.parseFilter(TasksCore.filterAddresses(c.q, c.home || ''), {self.PEOPLE}, '', c.today)))")
        wrong = [(c["name"], c["q"], g) for c, g in zip(self.CASES, got) if g != c["want"]]
        assert not wrong


class TestFocusCases:
    """For today, and overdue, case by case: the cases the server's rule
    runs through too (taskFocus, taskOverdue; go/testdata/focus_cases.json)."""

    CASES = json.loads((CORE.parent.parent / "go" / "testdata" / "focus_cases.json").read_text(encoding="utf-8"))

    def test_the_cases_the_server_has(self):
        got = run_core(f"{json.dumps(self.CASES)}.map(c => [TasksCore.isFocus(c.task, c.today), TasksCore.isOverdue(c.task, c.today)])")
        wrong = [(c["name"], g) for c, g in zip(self.CASES, got) if g != [c["focus"], c["overdue"]]]
        assert not wrong and len(got) >= 10


class TestTabDays:
    """The days a tab's date words cover for a task's start (tabDays), read
    on TODAY (2026-07-26), and what the tab offers by them."""

    NOT = (None, None, False)

    @pytest.mark.parametrize("q,days", [
        ("", NOT),
        ("#work list:todo", NOT),
        ("by:2026-07-30", ("2026-07-26", "2026-07-30", True)),
        ("by:+1", ("2026-07-26", "2026-07-27", True)),
        ("by:today", ("2026-07-26", "2026-07-26", True)),
        ("by:2026-07-20", NOT),                     # a past day: nothing left
        ("start:2026-08-03", ("2026-08-03", "2026-08-03", True)),
        ("start:2026-07-20", NOT),                  # before today
        ("start:>=2026-08-03", ("2026-08-03", None, True)),
        ("start:>=2026-07-20", ("2026-07-26", None, True)),
        ("start:>2026-08-03", ("2026-08-04", None, True)),
        ("start:>2026-07-25", ("2026-07-26", None, True)),
        ("start:>2026-07-26", ("2026-07-27", None, True)),
        ("start:<2026-08-03", ("2026-07-26", "2026-08-02", True)),
        ("start:<today", NOT),
        ("start:<tomorrow", ("2026-07-26", "2026-07-26", True)),
        ("start:<=2026-08-03", ("2026-07-26", "2026-08-03", True)),
        ("start:none", NOT),
        ("by:+3 start:none", NOT),
        ("due:2026-08-03", NOT),
        ("due:<=+2 due:none", NOT),
        ("by:+7 due:2026-08-01", ("2026-07-26", "2026-08-02", True)),
        ("by:+7 start:>=+2", ("2026-07-28", "2026-08-02", True)),
        ("by:+7 by:+3", ("2026-07-26", "2026-07-29", True)),
        ("start:>=+2 start:<=+5", ("2026-07-28", "2026-07-31", True)),
        ("start:>+5 start:<+3", NOT),               # days that don't meet
        ("start:2026-08-03 by:+3", NOT),
        ("start:someday", NOT),                      # names no day
        ("by:+3 due:someday", NOT),
        ("by:someday", NOT),
        ("start:<=today", ("2026-07-26", "2026-07-26", True)),
        ("start:<2026-08-01", ("2026-07-26", "2026-07-31", True)),   # across a month's start
        ("start:>=+2 start:<=+2", ("2026-07-28", "2026-07-28", True)),
    ])
    def test_days(self, q, days):
        got = run_core(f"TasksCore.tabDays(TasksCore.parseFilter({json.dumps(q)}, null, '', '{TODAY}').dates, '{TODAY}')")
        assert (got["from"], got["to"], got["dated"]) == days

    @pytest.mark.parametrize("q,start,one,today", [
        ("", None, False, False),
        ("by:today", "2026-07-26", True, True),
        ("by:+1", "2026-07-26", False, True),
        ("start:+3", "2026-07-29", True, False),
        ("start:>=+3", "2026-07-29", False, False),
        ("start:>=2026-07-01", "2026-07-26", False, True),
        ("due:+1", None, False, False),
        ("start:none", None, False, False),
    ])
    def test_what_the_tab_offers(self, q, start, one, today):
        got = run_core(f"(d => [TasksCore.tabStartDay(d), TasksCore.oneDay(d), TasksCore.takesToday(d, '{TODAY}')])"
                       f"(TasksCore.tabDays(TasksCore.parseFilter({json.dumps(q)}, null, '', '{TODAY}').dates, '{TODAY}'))")
        assert got == [start, one, today]

    @pytest.mark.parametrize("q,words", [
        ("by:today", "Nothing planned for today"),
        ("by:+2 #work", "Nothing planned up to <2026-07-28>"),
        ("start:>=+7", "Nothing planned from <2026-08-02>"),
        ("start:+3", "Nothing planned for <2026-07-29>"),
        ("#work", "Nothing here"),
        ("due:<=+1", "Nothing here"),
    ])
    def test_what_an_empty_tab_says(self, q, words):
        got = run_core(f"TasksCore.tabEmptyWords(TasksCore.tabDays(TasksCore.parseFilter({json.dumps(q)}, null, '', '{TODAY}').dates,"
                       f" '{TODAY}'), '{TODAY}', d => '<' + d + '>')")
        assert got == words

    def test_closed_takes_the_tabs_words_but_its_dates(self):
        got = run_core("TasksCore.undatedWords('by:+2  #work BY:today list:shop start:>=+7 @anna due:none buy')")
        assert got == "#work list:shop @anna buy"


class TestPrivateSpaceAddresses:
    """A private space's list private/<space>/<name> (ParseListAddress): its
    space is cut at the second slash, strictly three parts; every other
    address at the first, never at the last."""

    def test_the_parts_of_an_address(self):
        """The cases ParseListAddress runs through (TestListAddressParses,
        go/testdata/address_cases.json), each read as the server reads it."""
        cases = json.loads((CORE.parent.parent / "go" / "testdata" / "address_cases.json").read_text(encoding="utf-8"))
        got = run_core(f"{json.dumps([c['in'] for c in cases])}.map(r => TasksCore.listParts(r))")
        assert {c["in"]: {"space": c["space"], "name": c["name"]} for c in cases} == dict(zip((c["in"] for c in cases), got))

    def test_a_plain_name_on_a_private_spaces_page(self):
        got = run_core("[['todo', 'private/journal'], ['/todo', 'private/journal'], ['main/todo', 'private/journal'],"
                       " ['Private/Journal/To.Do', ''], ['private/todo', 'private/journal']]"
                       ".map(([r, h]) => TasksCore.listAddress(r, h))")
        assert got == ["private/journal/todo", "private/journal/todo", "todo", "private/journal/to.do", "private/todo"]
        task = "{title: 'x', list: 'private/journal/todo'}"
        assert run_core(f"[TasksCore.matchesFilter({task}, TasksCore.parseFilter('list:todo', null, 'private/journal')),"
                        f" TasksCore.matchesFilter({task}, TasksCore.parseFilter('list:todo')),"
                        f" TasksCore.matchesFilter({task}, TasksCore.parseFilter('list:private/journal/todo'))]") == [True, False, True]

    def test_who_writes_is_asked_of_the_private_space(self):
        people = "{writers: {'private/journal': {names: ['alice']}, private: {names: ['bob']}}}"
        assert run_core(f"['alice', 'bob'].map(n => TasksCore.writesIn('private/journal/todo', n, {people}))") == [True, False]
        assert run_core(f"['alice', 'bob'].map(n => TasksCore.writesIn('private/todo', n, {people}))") == [False, True]
        # Who can't be given tasks (a viewer, whatever a member list says) is
        # offered none; told no names, the page can't know.
        assert run_core("[['alice'], []].map(u => TasksCore.writesIn('dev/x', 'vera', {users: new Set(u)}))") == [False, True]


class TestTabNamed:
    """?view=<name> finds a filter tab by its name: `_` or a space, any case
    (OpenedTab in go/internal/tasksyntax/tasksyntax.go the same)."""

    def test_a_tab_is_found_by_its_name(self):
        names = json.dumps(["Today", "Next 2 days", "Waiting_on", "In  a\u00a0week"])
        got = run_core(f"['next_2_days', 'NEXT 2 DAYS', ' today ', 'waiting on', 'later', '', 'next__2_days', 'in_a_week']"
                       f".map(w => TasksCore.tabNamed({names}, w))")
        assert got == [1, 1, 0, 2, -1, -1, 1, 3]   # runs of spaces (a no-break one too) count as one

    def test_a_tab_is_found_by_its_mark_where_none_has_the_name(self):
        got = run_core("(m => [TasksCore.tabNamed(['Today', 'Soon'], m), TasksCore.tabNamed(['Soon', m], m), TasksCore.tabNamed(['Today'], m)])"
                       "(TasksCore.tabMark('soon'))")
        assert got == [1, 1, -1]


class TestViewNamed:
    """open and closed name their views in any case, spaces around them
    aside, as in an embed (viewWord in go/internal/tasksyntax/tasksyntax.go)."""

    def test_a_views_name_counts_in_any_case(self):
        got = run_core("['open', 'Open', 'CLOSED', ' closed ', 'today', 'opened', '', null].map(w => TasksCore.viewNamed(w))")
        assert got == ["open", "open", "closed", "closed", "", "", "", ""]


SET = [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today", "limit": "5"},
       {"name": "Work", "filter": "#work", "group": "none"}]


def tabs_after(op: str, arg: dict, tabs: list | None = None) -> dict:
    return run_core(f"TasksCore.tabsAfter({json.dumps(op)}, {json.dumps(SET if tabs is None else tabs)}, "
                    f"{json.dumps(arg)})")


class TestTabsAfter:
    """A set of tabs after an edit (tabsAfter): the whole set a save sends,
    which the server checks (TestCheckTabs in go/internal/tasksyntax)."""

    def test_add(self):
        tab = {"name": "Home", "filter": "#home", "group": "day", "sort": "due"}
        assert tabs_after("add", {"tab": tab}) == {"tabs": SET + [tab]}
        assert tabs_after("add", {"tab": tab}, tabs=[]) == {"tabs": [tab]}

    def test_rename(self):
        got = tabs_after("rename", {"name": "today", "to": "Now"})["tabs"]
        assert [t["name"] for t in got] == ["Open", "Now", "Work"]
        assert got[1] == {"name": "Now", "filter": "by:today", "limit": "5"}
        assert tabs_after("rename", {"name": "Open", "to": "Backlog"})["tabs"][0] == {"name": "Backlog", "open": "1"}

    def test_a_tab_the_set_has_not(self):
        assert tabs_after("rename", {"name": "Later", "to": "x"}) == {"error": "No tab of that name"}

    def test_edit(self):
        tab = {"name": "Work", "filter": "#work -#later", "group": "list", "sort": "created", "limit": "3"}
        assert tabs_after("edit", {"name": "Work", "tab": tab})["tabs"][2] == tab
        # Open keeps a name and a WIP limit alone.
        got = tabs_after("edit", {"name": "Open", "tab": {"name": "All", "filter": "#x", "group": "day", "limit": "6"}})["tabs"][0]
        assert got == {"name": "All", "open": "1", "limit": "6"}
        got = tabs_after("edit", {"name": "Open", "tab": {"name": "All", "limit": ""}})["tabs"][0]
        assert got == {"name": "All", "open": "1", "limit": ""}

    def test_move(self):
        names = lambda got: [t["name"] for t in got["tabs"]]
        assert names(tabs_after("move", {"name": "Work", "by": -1})) == ["Open", "Work", "Today"]
        assert names(tabs_after("move", {"name": "Open", "by": 1})) == ["Today", "Open", "Work"]
        assert names(tabs_after("move", {"name": "Work", "by": 1})) == ["Open", "Today", "Work"]

    def test_delete(self):
        assert [t["name"] for t in tabs_after("delete", {"name": "work"})["tabs"]] == ["Open", "Today"]

    def test_delete_takes_any_filter_tab(self):
        # Today, the first filter tab, goes as any other; so does the last:
        # Open alone is a set.
        assert [t["name"] for t in tabs_after("delete", {"name": "Today"})["tabs"]] == ["Open", "Work"]
        last = [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"}]
        assert tabs_after("delete", {"name": "today"}, tabs=last) == {"tabs": [{"name": "Open", "open": "1"}]}
        # One's own set has no Open: its last tab goes too.
        assert tabs_after("delete", {"name": "Mine"}, tabs=[{"name": "Mine", "filter": "@me"}]) == {"tabs": []}


# A field of the edit form as it was (A), as someone else left it (B) and as
# it is typed here (C); Repeat's three and Keep are one.
MERGED = {
    "title": ({"title": "A"}, {"title": "B"}, {"title": "C"}),
    "description": ({"description": "A\n\n- [ ] box"}, {"description": "A\n\n- [x] box"}, {"description": ""}),
    "due_date": ({"due_date": None}, {"due_date": "2026-08-01"}, {"due_date": "2026-08-02"}),
    "start_date": ({"start_date": "2026-08-01"}, {"start_date": None}, {"start_date": "2026-08-02"}),
    "tags": ({"tags": []}, {"tags": ["b"]}, {"tags": ["c", "b"]}),
    "importance": ({"importance": "normal"}, {"importance": "high"}, {"importance": "low"}),
    "list": ({"list": ""}, {"list": "b"}, {"list": "hiring/c"}),
    "assignee": ({"assignee": "ann"}, {"assignee": None}, {"assignee": "bob"}),
    "repeat": ({"rec_type": "weekly", "rec_interval": 1, "rec_from": "due", "keep": False},
               {"rec_type": None, "rec_interval": 1, "rec_from": "due", "keep": True},
               {"rec_type": "weekly", "rec_interval": 2, "rec_from": "due", "keep": False}),
}


def merged(cases: list[tuple]) -> list[dict]:
    """mergeOpened for each (base, seen, typed, now[, sent]), its empty parts left out."""
    out = run_core(f"{json.dumps(cases)}.map(c => TasksCore.mergeOpened(...c))")
    assert all(set(r) == {"write", "move", "conflict"} for r in out)
    return [{k: v for k, v in r.items() if v} for r in out]


class TestTheOpenFormsMerge:
    """What becomes of an open form when its task changes from outside
    (mergeOpened): typed text stays, a field changed elsewhere isn't written
    back as it was."""

    @pytest.mark.parametrize("field", MERGED)
    def test_each_field(self, field):
        whole = {k: v for a, _, _ in MERGED.values() for k, v in a.items()}
        a, b, c = ({**whole, **part} for part in MERGED[field])
        now = MERGED[field][1]
        assert merged([
            (a, a, c, a),               # nothing changed outside
            (a, a, a, b),               # untouched
            (a, a, b, b),               # the same typed here
            (a, a, c, b, now),          # a save without an answer had arrived
            (a, a, a, b, now),          # … and the field was typed back since
            (a, a, c, b),               # both changed
            (a, a, c, b, MERGED[field][2]),   # … after a save that hadn't arrived
            (a, a, a, b, MERGED[field][2]),   # … and the field was typed back since
            (a, b, a, b),               # reads other than the task from the start
            (a, a, c, a, MERGED[field][2]),
        ]) == [{}, {"write": now}, {"move": now}, {"move": now}, {"move": now}, {"conflict": now}, {"conflict": now}, {"conflict": now}, {}, {}]

    def test_each_field_goes_its_own_way(self):
        a, b, c = ({k: v for parts in MERGED.values() for k, v in parts[i].items()} for i in range(3))
        typed = {**a, "title": c["title"], "tags": b["tags"]}
        [out] = merged([(a, a, typed, b, {"title": "earlier"})])
        assert out == {"conflict": {"title": "B"}, "move": {"tags": ["b"]},
                       "write": {k: v for k, v in b.items() if k not in ("title", "tags")}}

    def test_a_field_the_save_did_not_send_is_not_its_own(self):
        """Someone else put the notes back to what they were: the save sent only the title."""
        base, now = {"title": "A", "description": "B"}, {"title": "A", "description": "A"}
        assert merged([(base, base, {"title": "A", "description": "C"}, now, {"title": "T"})]) == [
            {"conflict": {"description": "A"}}]

    def test_every_and_from_done_say_nothing_without_a_repeat(self):
        def rep(kind, every, keep=False):
            return {"rec_type": kind, "rec_interval": every, "rec_from": "due", "keep": keep}
        weekly, off, off3 = rep("weekly", 3), rep(None, 1), rep(None, 3)
        kept, kept3 = rep(None, 1, True), rep(None, 3, True)
        assert merged([
            (weekly, weekly, off3, off),            # taken off here and there
            (weekly, weekly, weekly, kept, kept3),  # Keep, saved from here without an answer
            (off, off, off3, weekly),               # touched, as Save sees it
            # Keep alone sent, and it had arrived; the form's Every had been 3 all along.
            (off, off, weekly, kept, {"keep": True}),
            (off3, off, weekly, kept, {"keep": True}),
            # Only the title was sent, and someone else changed Every.
            (weekly, weekly, rep("weekly", 2), rep("weekly", 1), {"title": "T"}),
        ]) == [{"move": off}, {"move": kept}, {"conflict": weekly}, {"move": kept}, {"move": kept},
              {"conflict": rep("weekly", 1)}]

    def test_a_field_the_form_or_the_task_does_not_have(self):
        a, b = {"title": "A", "assignee": None}, {"title": "A", "assignee": "bob"}
        assert merged([
            ({"title": "A"}, a, {"title": "A"}, b),       # no such field in the form
            ({"title": "A"}, a, a, b),                    # not in what the form began with
        ]) == [{}, {"conflict": {"assignee": "bob"}}]
        # Not told of now: not "taken off", nothing at all.
        assert run_core("""Object.values(TasksCore.mergeOpened({assignee: null}, {assignee: null}, {assignee: 'ann'}, {title: 'A'}))
            .map(Object.keys)""") == [[], [], []]
        # A name that is no one's (undefined) is typed all the same.
        assert run_core("TasksCore.mergeOpened({assignee: null}, {assignee: null}, {assignee: undefined}, {assignee: 'bob'})") == {
            "write": {}, "move": {}, "conflict": {"assignee": "bob"}}

    def test_a_task_gone_or_a_new_one_changes_nothing(self):
        a, b = {"title": "A"}, {"title": "B"}
        assert run_core("[TasksCore.formOf(undefined), TasksCore.formOf(null)]") == [None, None]
        assert merged([(a, a, a, None), (a, a, b, None, b), (None, None, a, b)]) == [{}, {}, {}]
        # Not known as what it was seen: nothing typed is taken for the task's.
        assert merged([(a, None, {"title": "C"}, b), (a, None, a, b)]) == [{"conflict": b}, {"write": b}]

    def test_a_task_that_went_to_a_space_only_read(self):
        """Who may write is not a field: what was typed stays, and is said."""
        out = run_core("""(() => {
            const t = {id: 'a', title: 'A', list: 'x', private: false}, base = TasksCore.formOf(t);
            return TasksCore.mergeOpened(base, base, {...base, title: 'typed'},
                TasksCore.formOf({...t, title: 'B', list: 'hiring/x', space: 'hiring'})); })()""")
        assert out == {"write": {"list": "hiring/x"}, "move": {}, "conflict": {"title": "B"}}

    def test_what_the_form_reads_of_a_task(self):
        bare, full, kept = run_core("""[{id: 'a', title: 'A', description: '', tags: [], keep: false},
            {title: ' A\\nB ', description: '\\r\\n a\\r\\nb\\rc \\n', due_date: '2026-08-01', start_date: '', tags: ['x', 'Y'],
             recurrence: {type: 'monthly', interval: 2, from: 'completion', day: 31}, importance: 'low', list: 'dev', assignee: 'ann'},
            {title: 'A', keep: true, recurrence: {type: 'weekly', interval: 2, from: 'due'}}].map(TasksCore.formOf)""")
        nothing = {"title": "A", "description": "", "due_date": None, "start_date": None, "tags": [], "rec_type": None,
                   "rec_interval": 1, "rec_from": "due", "keep": False, "importance": "normal", "list": "", "assignee": None}
        assert bare == nothing
        assert full == {"title": "AB", "description": "a\nb\nc", "due_date": "2026-08-01", "start_date": None, "tags": ["x", "Y"],
                        "rec_type": "monthly", "rec_interval": 2, "rec_from": "completion", "keep": False,
                        "importance": "low", "list": "dev", "assignee": "ann"}
        assert kept == {**nothing, "keep": True}
