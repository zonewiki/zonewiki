# Search

Part of Zonewiki's spec (see `AGENTS.md` for the index).

What a search is asked first (Query syntax, How words match), then what it gives back (Results) and who finds what (Who searches what).
How it works follows: Indexing, Ranking, Semantic search (opt-in), The index on disk.
Measuring retrieval, at the end, says how search's quality is measured on your wiki and on Zonewiki's sample wiki.

Search runs on the server, over pages and tasks alike.
It answers the search modal (Ctrl+P, `js/search.js`), the results page `/search`, `GET /api/search` and the MCP tools `search_wiki` and `search_tasks` (`docs/spec/mcp.md`).
Search is case-insensitive.

## Query syntax

A query is words, and what filters them (`Query`, the same in `/api/search`, `/search`, `search_wiki` and `search_tasks`' query; listed in the `?` help modal):

| Syntax | Means | Example |
|--------|-------|---------|
| words | Docs with any of them, each scored on its own (How words match) | `roof repair` |
| `"exact phrase"` | The words as a phrase (case, accents and spacing ignored) | `"alex again"` |
| `-word` | Its stem must not occur | `-dockers` excludes "docker" |
| `-"phrase"` | The phrase must not occur | `-"next steps"` |
| `#tag` | Pages by frontmatter `tags:`, tasks by their tags, case ignored | `#recipe` |
| `-#tag` | Without the tag | `-#done` |
| `edited:` | A year, month or day, as a prefix | `edited:2026-09` |
| `after:` | On or after | `after:2026-07-01` |
| `before:` | Strictly before | `before:2026-08` (July and earlier) |
| `-edited:` | Not then | `-edited:2026-09` |
| `-after:` | = `before:` | `-after:2026-07-01` |
| `-before:` | = `after:` | `-before:2026-08` |
| `is:` | Only this kind: `page` (a page that is no note), `task`, `note` | `is:task` |
| `-is:` | Not this kind | `-is:note` |
| `is:open`, `is:done` | Only tasks of this status: open, or done (done or won't do) | `is:open` |
| `-is:open`, `-is:done` | Not tasks of this status; pages stay | `-is:done` |
| `in:` | Only what is kept there: `main` (the main space), `private` (your own), a space's name | `in:dev` |
| `-in:` | Not what is kept there | `-in:private` |

An unclosed quote, a lone `-` or `#`, an invalid date (`edited:soon`), another kind (`is:tasks`) or a name no group could have (`in:a_b`) stay text.

### A query is a few words

A query is at most 500 characters (`MaxQueryChars`): a longer one is cut at its last space before that (`cutQuery` in `ParseQuery`; the browser's title filter likewise), and the assistants' `search_wiki` and `search_tasks` refuse it, saying so.
It ranks by its distinct words, each once and at most 32 of them (`queryWords`), and only the first 8 of those that match no word of the index are looked for as typos (`fuzzyWords`, How words match).
Each such word is compared with every word of the index, so before these limits a query as long as an address may be (a megabyte, the search modal's GET or a public wiki's visitor's) kept a processor busy for hours.

### Kinds and places

`is:` and `in:` say which docs a search wants, by what they are, where they are kept and, for a task, how far it is (`Query.Kinds`, `Places`, `Statuses` and their exclusions, parsed by `ParseQuery`; `AcceptsWhere` in `go/internal/search/retrieval.go` asks them of a doc):

- **The kind** is a task's for a task, a note's for a page whose slug is a note's (`IsQuicknote`: at the top of a user's private folder, as the Notes page lists them), a page's for any other page or section.
- **The status** is a task's alone: `open` while it isn't done (`Task.IsOpen`), `done` once it is done or closed as won't do, as the search's results say it (`TaskStatus`).
  So `is:open` and `is:done` keep tasks only, and `-is:done` leaves the done tasks out and every page in.
- **The place** is a page's (`PlaceOf`) or a task's (`OwnerPlace`, its list's): `main` for the main space's and the wiki's guide, `private` for a user's own, the space's name for a made space's, nothing for no one's, which no `in:` names (`PlaceName`).
- **Several of one are either**: `is:page is:note` keeps pages and notes, `in:dev in:private` the group's and your own.
  A `-` one leaves its kind or place out, whatever else the query says.
- **They only narrow**: what the asker may not see is left out before (`DocHider`), so `in:dev` finds nothing for someone outside dev, as it would if there were no such space, and `in:private` is always the asker's own.
  So `in:main` finds nothing for someone outside a main space that leaves them out, nor for a connection that doesn't reach it, the wiki's guide included (which only who is in the main space finds: `Finds`): the same as a name no space has.
  `main` and `private` are words of the syntax, no space's or group's name (The names no group has in `docs/spec/users.md`), though a group made by hand before may be in the file still, and `in:` can't name it.
  `everyone` is no place's word: `in:everyone` finds nothing, like any name no space has.

They are filters like the others (What ranks and what filters): they rank nothing, an excerpt marks nothing of them, and the semantic hits obey them too.
The search modal's chips and Where menu write them (Filters in `docs/spec/navigation.md`); `search_wiki` and `search_tasks` take them in their query, so an assistant asks for a group's pages or a user's private tasks as the browser does.

### Date filters

A page's date is its last edit, a task's its last activity (`LastActivity`: the latest of completion, history events, comments and creation).
Partial dates compare as prefixes, so `before:2026-08` is July and earlier.
Undated docs fail a date filter (`SearchDoc.Date`).
A query of only filters lists everything passing, newest first (`RankedDocs`, `Query.Lists`), e.g. `edited:2026-09` or `is:task in:dev`, as long as one of them is a date, a kind or a place to keep: only tags rank by the tag words, and only exclusions find nothing.

### What ranks and what filters

`Query.Text` (words and phrases, no operators) ranks, both by keyword and by meaning, and is what excerpts mark;
the rest are filters (`Accepts`, applied before ranking, so meaning hits obey them too).
A query of only tags ranks by the tag words (`RankingText`); one of only exclusions finds nothing.
`search_tasks` is the exception: a query without words (only `-word`, `#tag`, date, `is:` or `in:` filters) filters the tasks asked for and keeps the tool's `order`, so one of only exclusions lists the tasks without them.
Docs carry lowercased `Tags` for this (`mdtext.PageTags`, `TaskSearchDocs`).

In the search modal the instant title filter fuzzy-matches only the query's words (`queryWords` in `js/mdtext.js`, mirroring `Query`: quotes dropped, `-…`, `#tag`, date-filter, `is:` and `in:` parts left out, so a query of only `#tag` shows no title hits),
while Content matches get the raw query.

### Stopwords

English and German function words ("the", "is", "in", "und", "für") are dropped from the **query**, never from the index, unless that leaves nothing ("what is this" still searches) (`stopwords`, `queryWords`).
In a small wiki they aren't in every page, so BM25 gave them weight: a question phrased as a sentence ranked pages by its filler words.
Words that are also nouns or names (may, will, it, man) are not in the list.
Excerpts don't mark them either; a phrase match still marks the whole phrase.

## How words match

- **Multi-word queries** score each term independently (rarer terms weigh more via IDF); the whole phrase no longer has to appear verbatim.
- **Words in any script**: `Tokenize` splits on runs of letters/digits (`[^\W_]+`), so "Müller" is one word,
  and folds case and accents (`fold`: ü→u, é→e, ß→ss), so `muller`, `MÜLLER` and `Müller` match each other.
- **Stemming** (`stem`) collapses inflections (run/runs/running, database/databases) so word variations match.
- **Partial words** match via prefix expansion; **typos** match via an edit-distance fuzzy fallback (`difflib`) only when a term has no exact/prefix hit, for the first 8 such terms of a query (A query is a few words).
- **Title boost**: title tokens are folded into the document token bag `TitleWeight` (3) extra times, so title matches rank higher.
- **File and folder names**: a page's slug words are in its token bag once (pages and sections alike),
  so `robin` finds `messages/2026-06-18_roof-update-alex-robin` even when the text never says it;
  once, like one mention in the text, so a file name never outranks what pages say.
- **Link targets are not indexed** (`StripLinkTargets`, pages and tasks): the `(url)` of `[text](url)`/`![alt](url)` and the URL of `[id]: url` definitions are dropped before tokenizing and excerpting, the link text stays.
  Otherwise every page with a `/page/…` link matched `page`.
  Bare URLs in the text stay searchable.

### Exact phrase first

A document containing the query's words as a phrase (case, accents and spacing ignored, stopwords included) moves to the front (`Phrase`, `phraseFirst`),
in BM25 order,
even one the ranking had cut off: "alex again" puts the note saying "Alex again" above notes with both words apart.
Browser search and `search_wiki` alike; the result opens the section with the phrase (`BestSections`).
The squashed text is checked in the index file (`TextHas`, The index on disk), or for a doc not in it, read again and kept for a while (`DocTexts`).

## Results

### The result list

`GET /api/search?q=...` collects every page **and** all task titles/descriptions as documents, ranks them, and returns JSON: `[{ slug, title, excerpt, href, meta, sign, type? }]` (`sign`: `private`, `people` or empty, drawn before `meta`).
It returns up to 15 results (pages + tasks combined; `SearchLimit`), or `&limit=N` (1–100, `SearchMaxLimit`).
`href` is the server-computed destination URL for the result; task results have `type: "task"` and `task_id` fields.
With semantic search each ranking goes as deep as the list must be long (`RankedDocs`, `depth`).

The search modal asks for 16: when the 16th comes back it shows 15 and an **All results →** link (`.search-more`) to `/search?q=…` (plus `&unlinked=1` when that box is checked),
which lists up to 50 (`SearchPageLimit`) under a count ("17 results", "The first 50 results").
`GET /search?q=...` renders a full results page for direct links / no-JS fallback.

### The line under a result

`meta` (`ResultMeta`) is the small line under a result's title in the modal and on `/search`, telling alike titles apart:
a page's folder and last edit (`main/conversations/2026-07-08_alex-sam-debrief · edited 2026-10-02`), and who made that edit where git says (`· edited 2026-10-02 by anna`: Who changed a page last, below),
a task's list and status (`Tasks › zoo · done 2026-05-01`).

**It says whose a result is, a space's and your own by sign and name, not by path**: a page of a group of yours reads people and `dev · edited …` (`dev/specs` in a folder there),
one of your private pages a lock and `Private/notes · …`, the space by its title, with its name where another space of yours has that title,
a task of a group's list people and `Tasks › hiring · open`,
a private task a lock and `Tasks › …`;
what is the main space's has no sign, and its pages' folder is named with the space's: `main/conversations/…`, `main · …` for a page at its top.

### Who changed a page last

A page result says who made its last change, after its date: in the search dialog, on `/search` and in `search_wiki` (`edited: 2026-10-02 by anna`).

| The last change was | The line says |
|---|---|
| A user's, in the browser or committed in a terminal | `by anna` (the commit's author) |
| A user's assistant's | `by anna through Claude` where its connection named it, as Changes says it (Which assistant in `docs/spec/mcp.md`), else `by anna's assistant` |
| An assistant's that names no user (from before the wiki was named) | `by an assistant`, `by an assistant through Claude` |
| A public wiki's visitor's | `by anonymous` |
| Zonewiki's own (a page made at start, a migration) | nothing more |
| Not committed yet, or the file changed on disk or was checked out after its last commit | nothing more: whose that change is isn't known |

The date is the file's (Date filters, above); the name is its last commit's, and is said only while the file is no newer than that commit (to the second git keeps),
so a draft auto-saved and not committed,
an edit on disk or a checkout is never put in the name of whoever committed before.
A rename is a change: a page's last commit is then its rename.
Whether an assistant made it, and which, is asked of the commit as everywhere else, by its `Assistant` trailer (`commitMarkOf`: Which assistant in `docs/spec/mcp.md`; a token's is "anna's assistant"), and the name is the one a page's history shows (`CommitAuthor`: not Zonewiki).

**Who learns it**: whoever finds the result, which shows only to who may see the page.
A public wiki's visitor learns no user's name, as in a page's history (`PageLog`): an assistant's change says `by an assistant through Claude`, a visitor's `by anonymous`, a user's nothing more.
Sharing mode names them, as Changes and a page's history do; it leaves out the pages not for sharing, as for every result.

#### How who changed a page is known

**Each page's last commit is kept in memory** by the page's path (`LastCommits`, a field of `Wiki` in `go/internal/wiki/wiki.go`, filled by `go/internal/pages/lastchange.go`: its author, its time, whether an assistant made it and which), so a search asks git nothing per result:

- **The first search scans the history** (`scanLastCommits`): one `Log` of the history (`storage.History`; `git log --name-status`) from the newest commit back, stopped once every page on disk is seen (a merge a remote brought is no page's last change, as git's log without `-m` gave it no files) (so to the history's start when a page was never committed or not changed since the first commit).
  The search starts it before it ranks (`LastCommitsSoon`), and it runs on beside it; a search waits for it until a second after it started (`LastCommitWait`), and until it is done results go without names.
- **After that, a search looks at the history's stamp** (`History.Stamp`, `go/internal/gitstore/history.go`: the change time, size and inode of `.git/logs/HEAD` and `.git/index`, two `stat`s), which every commit, reset, checkout and pull moves, Zonewiki's and a terminal's alike; where it can't be told (no reflog, a stat that failed) git is asked each time.
  When it moved, the history is asked for the versions since (`lastCommitsSince`: one `Log` after the commit it knew up to the head): a page they changed takes the newest, a page they deleted has none.
  When the commit it knew is no longer in the history (a reset, a rewrite: the history's `ErrNoVersion`), the history is scanned again.
  A space made meanwhile is scanned alone.
- **Nothing of it is on disk**: each start scans at its first search.
- **A space that can't be read stops no other** (`go/internal/pages/lastchangeagain.go`): a history that couldn't be read, a scan past `ScanTimeout` (ten minutes) among them, is logged and passed over, and only its own pages go without names.
  The first request a minute later has it read again in the background, then after twice the wait each time, up to an hour (`RetryWait`, as the idle saves), so its pages have their names again without a restart, and no search waits for it.
  Where only the history failed, it is read on from the commit known.
  A space gone, or made anew at the same key, takes along what was kept of the one before; while the wiki's spaces can't be told at all, no result has a name.
  The pages are listed part by part where the whole wiki can't be (`PagesApart`); a store scanned while a part of it wasn't listed is scanned once more when that part lists again.

What it costs (the scan, a search after a commit, a search when nothing moved, the memory) is measured by `BenchmarkWhoChanged` in `go/internal/wiki/bench_test.go`; the numbers are in How big a wiki can be in `docs/spec/deployment.md`.

### Results open the matching section

A page result's `href` gets the anchor of the section the query matched, and its excerpt comes from that section, so the excerpt shows what the link jumps to (`BestSections`, `doSearch`).
The section is one whose own text has the query as a phrase,
else the best BM25-scored one whose own text (heading and body, not the page title) has a query word (`matches`),
else, for a page found by meaning, its most similar section.
A page matched only by its title gets no anchor (every section would match equally),
nor does a match before the first heading or under a `####`+ heading, which has no id (`SectionAnchorOf`: h1–h3 only).
Sections come from the same split as retrieval (`PageChunks`).

### Excerpts

An excerpt (`Excerpt`) shows a window around the first match, HTML-escaped, with every match in it marked (`<mark>`).
Matches are whole words found the way the index finds them (`matchSpans`: same stem, prefix, else fuzzy), so `running` marks "runs" and `art` never marks the inside of "restart".
A multi-word query found as a phrase (case and accents ignored) is marked as one span instead.

### Highlights on the opened page

A page result's `href` carries the words that matched as `?hl=…` (before the `#anchor`) (`MatchedWords` in `go/internal/textsearch/excerpt.go`, `initSearchHighlights` in `js/search.js`),
as written in that page,
so stems,
typos and phrases are already resolved ("running" → `hl=runs`, a phrase as one `hl`);
at most 10, tasks get none.

The page marks every whole-word occurrence (`mark.search-hl`; phrase words may be separated by any whitespace), skipping `<pre>` code (highlight.js rewrites it) and task list embeds (`.tasks-app`).
A bar (`.search-hl-bar`, bottom centre, top on phones where the bottom edge holds the tab bar) shows the terms and "2 of 5" with ↑ ↓ ×.
It starts at the first match inside the section the `#anchor` opened.

| Key | Does |
|-----|------|
| **n** / **N** | Next / previous match (in the capture phase, so a task list embed's `n` doesn't also open a new task) |
| **Esc** or × | Unmarks and drops `hl` from the URL (`history.replaceState`); this Esc goes no further, so a task list embed's selection stays until the next Esc |

Listed in the `?` help.

### Selecting a task result

Selecting a task result (search modal or `/search` page) opens `/tasks?task=<id>&view=<open|closed>` on the tab matching the task's state,
plus `&list=<name>` for a task in a separate list, so it opens that list,
plus `&year=YYYY` for a task in an earlier year's archive,
with that task selected,
scrolled into view and briefly highlighted (`.task-flash`) — rather than the bare `_tasks` storage slug.
The link is by id, not title: titles can repeat or contain a `#word` the filter field would read as a tag.
Built by `TaskHref` (the search modal uses the result's `href`).
A page's "Linked tasks" entries use the same link.

### Three sections of a page at most

**`search_wiki` gives at most three sections of a page** (`sectionsPerPage`, `capPerPage` in `Retrieve`): a page about the query filled the list with its sections,
where an assistant wants to see what else there is and can read the page for more.
The sections after a page's first three are left out and the next results move up, so the list is as long as asked for.
Tasks aren't counted.

## Who searches what

A search finds what its user may see and nothing else, and what they may not see takes no part in how their results rank (Private pages and Group pages in `docs/spec/users.md`).

- **An index per place, and a search reads those of the places its asker sees**: search's keyword index (BM25) is kept place by place (`IndexCache`, `PlaceOfDoc`):
  the shared pages, the shared tasks, a user's private pages, their private tasks, a group's folder, a group's lists' tasks.
  A search asks each place whether who asks sees it (`DocPlace.SeenBy`: `Sees`, the permission model's one question, and of a place's tasks `SeesTasksAt`, which no visitor passes) and reads the indexes of those that say so, together
  (`IndexCache.View`, `textsearch.Layer`, `Index.View`;
  their document counts, frequencies and lengths are joined at query time, so they rank exactly as if one index held what the viewer sees),
  while another user's words,
  counts and lengths take no part in anyone's ranking,
  nor in the vocabulary that prefix and typo matching draw on (else a typo that stops matching would tell that a word is in a private page).
- **The shared index is one place's among the others**: no index is taken to be every asker's.
  The shared pages are the shared place's, read because that place says who asks sees them, which it says to everyone who can search
  (a public wiki's visitor too), and the shared tasks because it says who asks sees its tasks, which it says to everyone but a visitor;
  a search for someone it didn't take would read nothing of it (`TestTheSharedIndexIsChosenByItsPlace` in `go/internal/search/retrieval_test.go`),
  and `TestEveryAskerReadsTheIndexesOfTheirPlaces` holds which places' indexes each kind of asker reads.
  The shared place's docs are kept among the others' (`IndexCache.Places`), with no field, key or function of the cache their own;
  `TestSearchKeepsNoIndexForEveryoneApart` holds the one spot where search's code names the shared place
  (its files are in the index folder itself).
- **What says a task's words is with the tasks**: a place's tasks have an index beside its pages', the shared place's as a user's and a group's,
  and a page with `[[task:…]]` is in it too, with its sections (`PlaceOfDoc`, `SearchDoc.TaskRefs`):
  such a page is indexed with the tasks' titles in the references' place (`pageWords`: the registry's `Words`, the `task` kind's), so its words are a task's.
  Who sees the place's tasks reads that index, and who doesn't reads nothing of it.
  That is a public wiki's visitor (Public wikis in `docs/spec/security.md`): their search is over the shared pages without a task reference and nothing else,
  so what they find, in which order, and which prefix or typo matches, is what a wiki holding only those pages gives, whatever the tasks say.
  (In one index with the pages, a task's word stopped a visitor's typo from matching and moved their ranking: asked word by word, that told what the tasks hold.)
  For everyone else the two indexes are read together and rank as one.
  A page moves between them when it gets or loses its first reference, with its next search, as any edit is followed (Keeping the index current)
  (`TestAVisitorsSearchReadsNothingOfATask` in `go/internal/web/retrieval_test.go`, `test_a_visitors_search_takes_nothing_from_what_they_are_not_shown` in `tests/test_public.py`).
- **A page saved while a search runs gives nothing of a task either**: a doc is made when the search lists the pages, and its text is read from the file again after, for its tokens and for what a result shows (What is indexed).
  A save in between may have put a `[[task:…]]` into the page, and then the text read says the task's title.
  So each read tells whether the file as read has a reference, and a doc that was made from a file without one gets nothing of it, nor the other way round (`SearchDoc.read`):
  no text, token, heading or excerpt, whenever the save came and whatever the file's time says (two saves within one tick of the file system's clock leave it the same).
  The doc keeps what it was made with (its title, its slug's words), and the next search makes the page's docs anew, in the index they belong to (`DocFile.stale`).
  On a wiki that visitors edit they make such saves themselves, and a reference needs only the first characters of a task's id.
  For someone signed in, a page whose save during their search gave it its first reference, or took its last, is missing from that one search; any other save shows in it as before
  (`TestAPageSavedDuringASearchGivesAVisitorNoTask` in `go/internal/web/retrieval_test.go`).
- **A group's pages** are one index, a layer of the view (or what the view starts from, where the group has more docs than any other place the asker reads): the keyword index of the shared pages has nothing of a group's;
  its pages are searched along with the shared ones by its members and nobody else, as a user's private pages are by them
  (`PlaceOfDoc`, `DocPlace`, `Index.View`; with the group's lists' tasks, A group's lists in `docs/spec/tasks.md`),
  so a group's words, counts and lengths take part in no one else's ranking, and a typo of a word only the group has suggests nothing to anyone else.
  Its index is made when a member first searches, for all of them, and kept in files of the group's own (A group's index files):
  every further member's search finds it there, a start too,
  and a page changed in the folder after is a change to it, not a reason to make it again (Nothing is kept per viewer)
  (`TestAGroupsPagesAreInItsMembersIndexAlone`, `TestAnEditInAGroupReadsOnlyThatPage`, `TestAGroupsIndexIsAFileOfItsOwn` in `go/internal/search/retrieval_test.go`).
- **The semantic index** holds every page's vectors, but a search looks only at the visible ones (pages, sections, tasks, Related, and the pages a new page is compared with).
  A similarity is between the query and one doc, with a fixed floor: no other doc takes part in it, so what an asker doesn't see moves nothing there.
  A page with `[[task:…]]` has its tasks' titles in its vectors too: a visitor's Related leaves such pages out, and shows none on one (`Search.RelatedPages`).
  The semantic index follows the pages on its own, after a save, so a page's vectors can be of an earlier text than the page's now:
  each page there says whether the file its vectors were made from had a reference (`semPage.TaskRefs`, kept in the cache),
  and vectors that say tasks' titles rank only a doc that says them too, which only who sees tasks searches (`vectorsFor`), and are compared for no visitor's Related (`semantic.Index.RelatedWhere`), whatever the page says now.
  That is asked where the vectors are scored, before the best are cut off, so what is left is what a wiki without that page gives
  (`test_vectors_made_with_a_tasks_title_tell_a_visitor_nothing` in `tests/test_public.py`).
- **What is one user's own is in no index file** (The index on disk), and a group's is in the group's own files, which only its members' searches read:
  a user's private pages and private tasks are indexed in memory when they first search after a start,
  and their tasks' words are kept from one making to the next (`viewTokens`, by the docs' keys, up to 400,000 tokens),
  so their private archives are read for that once.

### Nothing is kept per viewer

The docs are kept by their place (`IndexCache.View`, `arrange`; `DocPlace`: the shared pages, the shared tasks, a user's private pages, a user's private tasks, a group's folder, a group's lists' tasks, no one's),
each place's with an index of its own (`PlaceDocs`, a `DocSet`: its docs' lengths and postings, numbered among themselves),
made when someone who sees the place first searches, and kept.
A place's tasks have an index beside its pages', with the place's pages that say tasks' titles (Who searches what).
A doc of the place that changes after is a change to that index (Keeping the index current):
the docs gone from it are left out, the new ones are a small layer beside it, and only past `MaxChanges` is the place's index built again.
So an edit in a group's folder costs the next member's search that one page, read and tokenized, whatever the folder's size, and costs no one else anything.
Who sees one page of a place sees them all, and so with its tasks (`CanSee` and `CanSeeTask` ask the place), so a search asks once per place and kind.
Its view is the index of one of the places its viewer sees with the others' as layers of it
(`Index.View`; `Index.Layer`, `textsearch.Layer`: an index's documents, some left out, numbered on from the documents before), put together per search: a few words, whatever the wiki's size,
since what the views share (each doc's place in the order, a place's docs with their numbers, what the changed docs take from its base's statistics) is worked out once per change of the place, not per viewer.
The view starts from the place with the most docs, so that the many are searched as an index is and the few beside them;
which place it starts from changes no hit, score or order (the tests compare each view with an index built over what its viewer sees).
So a group's pages are indexed once, not once per member,
a search never waits for an index because others searched since,
and memory doesn't grow with who has searched.
Before, each viewer had an index of their own, numbering every doc of the wiki for them;
the bench's pages-and-groups case in `docs/spec/testing.md` guards that nothing is made per searcher again.

## Indexing

**Ranking is BM25**, implemented in Go (`go/internal/textsearch`, a package of its own without Zonewiki's state; no database; `golang.org/x/text` for case folding and accents).
Pages and tasks are scored in **one combined index** so their relevance scores are directly comparable.

### What is indexed

- **Pages**, and their sections for `search_wiki` and section links (`PageChunks`).
  A page's documents are made once and cached in `SearchDocCache` keyed by slug, its sections in `ChunkDocCache`, invalidated per file when its stamp changes (the store's `Stamp`: on Linux the file's change time, size and inode), so on-disk edits stay reflected, one that keeps the file's time and size too.
  A page with `[[task:…]]` is indexed with its tasks' titles in the references' place, its sections as its own doc,
  so both are made anew when the tasks change too (`freshDoc`, `freshChunks`; `TasksMtimes`): a section is found by the title its task has now, and by none it had.
  One read of the file makes a page's doc and its sections, whichever of the two a search lists first (`PageSearchDocs`, `ChunkDocs`, `PageCache.take`), so a change costs a read, not two
  (`TestAPagesSectionsFollowItsTasks` in `go/internal/web/retrieval_test.go`).
- **Tasks**: their docs come from `TaskSearchDocs()`: title, description, comments, tags (as `#tag` words in the text, and as a `tags` list for the `#tag` filter) and the name of its list (`TaskSearchText`).

### A task's record

**A task's doc keeps its record, not the task** (`taskRecord`): everything a search filters and sorts by and a result shows (its title, list, assignee, tags, dates, status, whose it is),
without what is long (its description, comments and history).
The whole task is read from its file when it is asked for (`FullTask`, `taskfiles.TaskIn`): for a hit's text and excerpt, for its tokens when it is indexed, for an assistant's answer.
Its words are in the index file, as a page's are, so nothing is read to search.
So the closed tasks of a wiki's years are about 0.9 KB each in memory, not the tasks themselves twice (once parsed, once the search's copy).
Of a record's 0.9 KB, 360 bytes are the task's own fields (a record is a `Task` without its long ones, so everything that asks a task something asks a record the same),
180 the search doc every page and section has too,
and the rest its id, title and times;
its short words (a list's name, a user's, a tag, a day) are one string for all records that say them (`SharedText`).
Smaller than that would be another kind of doc for the search itself, not a leaner record.

**The records are the tasks' own, the docs search's** (`taskrecords.go`): `TaskRecords()` keeps every task's record (`TaskRecord`: the record, its file, its last activity, the SHA1 of its searchable text),
which the tasks' readers use too (`taskRecords`, `FindTasks`); `TaskSearchDocs()` makes a doc of each, keyed by the task's id, title and that sum (`taskDoc`), and keeps it while its record is the same pointer.
A record is one owner's task: two owners' tasks of one id (task files copied by hand, a pull, a backup put back) are two records, so a reader finds their own whatever another space has under its id (`oneRecordEach`).
What needs one task by an id takes the first of those its asker sees (`ResolveTaskRefs`, `TasksByID`, `TasksOfIDs`, `FindTasks`), the one an update (a batch one too) or a comment by the id changes (`findForWriteLocked`): the records are in the order it looks in.
So who sees both finds both, in `search_tasks` too, under one id and link, and by that id only the first can be opened or updated; a place in the manual order (dragged there, or given by an assistant) goes to the last, and tags given to several tasks at once to both.
A write by the id takes the first alone out of the files it lies in, the other stays as it is: ticked, skipped, closed as won't do, reopened or deleted (`tasklogic.Without`, `TestAWriteByAnIDKeepsTheOtherOwnersTask`), and a repeating task's next copy goes with the one reopened, also where it stayed in the shared space the task was moved out of, but not where another owner has a task of that id, whose copy it may be, nor where who reopens it only reads there (`staysThere`, `TestAReopenTakesTheNextCopyLeftInAnotherSpace`).
Several ids closed, reopened or deleted at once take of each id one task: the first their user may change, of those the call changes (open ones to close, closed ones to reopen; to delete, the first they may delete), and where they may change none the call is refused (`FirstOfIDs`, `TestABatchCompleteKeepsTheOtherOwnersTask`).
A task goes nowhere another of its id lies already (All or none, in `docs/spec/tasks.md`).
The sum is the semantic index's hash of the task, so a task is embedded again only when its text changes.

**Made file by file** (`TaskRecs.Files`): when a task file changes (its stamp as the walk of `taskfiles.Files` found it, `File.At`: on Linux its change time, size and inode, so a hand edit that sets the time back counts too), that file's records are made anew, from what the store has parsed, without a copy of the tasks (`taskfiles.Look`);
every other file's stay, unread.
A task that didn't change keeps its record and so its doc, which is how the index tells what did.

**An archive's records are kept in Zonewiki's folder** (`.zone/index/tasks/<hash>.gob`: `archiveDocs`, `SaveArchiveDocs`; the records with their last activity and sums, as made from the file with that stamp; raise `savedTaskDocsVersion` when they change),
so a start knows the closed tasks of earlier months without reading them: its first search reads no archive but for a hit in one.
An archive is read again when its stamp moves without a change of its text too (a `chmod`, a `chown`, a backup that hard-links it: `cp -al`, `rsync --link-dest` change its change time): that costs a read, nothing else.
The records of a list's folder that can't be listed, or of a task file that can't be read, are left out of search and kept saved, read back once they can be; those of an archive gone are removed.
Whose folder wasn't listed is said with the records (`TaskRecords`' unread): who sees that place is refused a search (A space that can't be read).
One task file that can't be read in a folder that was listed (no JSON, no permission, a link or a folder at its name) refuses nobody: its tasks are found by no one, the log names the file once per cause, and its records and vectors are kept as an unlisted folder's are; the tools and the web's search say that something is left out to who sees that place (A search that leaves something out).
In the SQLite store a damaged row of a task file fails its folder's listing, so there it counts as the folder.
An id found nowhere meanwhile isn't called deleted to who sees the place whose folder or file can't be read (`TasksOfIDs`);
for anyone else it is, as in a healthy wiki, unless the records kept of what can't be read have it.
After a start with the place already unreadable nothing is kept of it, so no id is called deleted to anyone until it can be read; a folder at a task file's name is then not noticed at all.
A task moved into that place, or made there, after the last look at the task files and before the place broke is in no kept record either: its id is called deleted to who doesn't see the place, until it can be read.
`TasksMtimes`, the key of the whole set, is the files' paths and stamps; where a folder can't be listed or a file read it says which, so the key changes as the folder goes and as it is back, and stays the same between: pages with `[[task:…]]` aren't made anew at each search.
A file that is there but can't be read is tried again at each look.
Whose a task is never comes from there: it is the folder its archive is in.

Ranking tasks for an assistant (`search_tasks` with a query, the tag hints of `create_task`) goes through this index too, among the tasks asked for (`SearchWhere`),
not through an index built over them each time, which read every one of them.
So an assistant's tasks are ranked as the browser's search ranks tasks: a word's weight is by how rare it is in the wiki the user sees, pages included, not among the tasks asked for.

### Memory

A page's or section's doc keeps only what all of its page's docs share (slug, title, tags, mtime, its file and the file's stamp) and, for a section, which of the page's sections it is:
not its text, its tokens, nor a section's heading, path, anchor or semantic key.
Those are read from its file again when asked for (`body`, `tokens`, `section`: a section's from its page split again),
which a search does only for the docs it shows or checks,
through `DocTexts`,
which keeps the texts and splits read again (and the texts squashed of docs not in an index file) up to 16 MB (`docTextsMax`) and then starts over.
A big wiki has hundreds of thousands of sections, and their docs were most of its memory: a doc is 128 bytes (`TestSearchDocStaysSmall`).
A task's own fields (its text, status, year, last activity) hang off its doc (`TaskRecord`), so a page's or section's doesn't carry them.
`search_wiki`'s fusion with semantic search matches a section by its key (`SemKey`), worked out only for the pages its semantic hits are on (each hit names its page).

So excerpts, highlights, section links and `search_wiki`'s passages read the files of the docs they show;
a page gone since is left out of the results, a page changed since gives its text now (the next search makes its doc anew).
Tasks keep their text.
Building an index asks for each document's tokens in turn and keeps only the postings,
a `-word` filter asks the postings (`DocsWith`),
and leaving out a changed page takes one pass over them (`Without`), once per change.
What that costs: a page that was edited is read and tokenized once, for the changes of its place's index (Nothing is kept per viewer),
a page that is one user's own once more at each start, when they first search (it is in no file),
and a rebuild past `MaxChanges` reads, splits and tokenizes everything, its tokens and its text squashed from one fold (`Indexed`, `TokensAndSquash`).

### Keeping the index current

The BM25 index itself is cached (`SearchIndex()`, `IndexCache`), keyed by the identities of the cached docs.
A change to a page or task does not build it again: the cache keeps the index made at the last rebuild,
leaves out the docs that are gone from it and adds the new ones (`Index.View`: what is left out, `Without`, and a layer of the new ones),
searched with the statistics of the docs that are left,
so hits,
scores and the order of equal scores are exactly those of an index built over them (tests compare the two on random edits);
a task that didn't change keeps its doc, so only what changed counts.
Only when the changes pass 2% of the docs (`MaxChanges`, at least 32) is it built again, so an edit costs a few percent of a rebuild on average.
Each place's index is kept this way, the shared place's as any other's, each for itself (`DocSet`: `update`, `settle`, `build`): a change in one is no change to another.

`IterPages` walks the wiki skipping `_*` and hidden folders (`SkipDir`), instead of walking `.git`'s objects;
a search lists the pages and their files' stamps once (`rq.StatsApart`; a listing that says nothing of any page, as the request ended, leaves the pages' docs and indexes kept for every request as they were, and the search answers an error, never "no results": `PagesListed`; so does MCP's `search_tasks` with words, which ranks the tasks by that index), for both its indexes and its results' task lists, instead of walking and checking every file three times.
Likewise it looks at the task files' times once for what its page docs and their sections are held to (`tasksKeyFor`): both indexes of one search go by the same tasks.

#### A space that can't be read

While a space's pages or tasks can't be read (its folder, a damaged row), who doesn't see it searches as ever and is told nothing.
Who sees it is refused, on `/search`, in the dialog and by `search_wiki` and `search_tasks`, with a sentence that a part of the wiki they see couldn't be read, no place named (`PagesListed`, `TaskDocsFor`: `ErrPartUnread`); `search_tasks` without words only where tasks can't be read.
The docs and vectors of its pages are kept as they were, neither read nor shown (`PerPage`, `semantic.Source.Files`), and its tasks keep their vectors: when it is back, only what changed is read and embedded, and what was deleted goes.
The index file of its tasks may be removed meanwhile (`sweep`: no doc is left in that index) and is built again when they are back; nothing else is lost.
A search asks before and after it whether all could be read, so tasks that fail while it runs refuse it too; a page whose read fails just then, after the listing, and that wasn't kept from before, is only missing from that one answer, which `search_wiki` and the web say.
Pages of equal score or day stand in the order of their spaces (`inPartOrder`), which is the same whether a space can be read or not.

#### A search that leaves something out

One page, a folder in a space or one task file that can't be read refuses no search; `search_wiki` and `search_tasks` end with grep_wiki's note then ("a part of the wiki couldn't be read"), and with nothing found say "in what could be read"; the web has a line of its own (below).
**The reads that made the answer say it, the door judges who is told**: the docs and indexes are everyone's, so what they lack is kept with the request whoever asks: the pages' slugs (`Req.PagesUnread`: `PerPage`'s; `Req.LeftOut`, what the listing went past), the owners of a broken task file (`Req.TasksBroken`), and the pages and tasks whose text couldn't be read later, for the index, a phrase or a result (`Req.DocsUnread`, of whichever index was searched).
`Search.LeftOut` says yes only for a page the asker finds (`HiddenPage`) in the folder asked for, a note where only notes are, and, where tasks are searched, for tasks of a place they see (`TasksLeftOut`) or a list of theirs that a task found may be in (`Req.TasksPart`), each as the query's `is:` and `in:` keep it (a list's place isn't told apart, so `in:` doesn't count there).
Anyone else gets the healthy answer to the byte; a page or file that is gone tells nothing.
A page that can't be read is tried again at each search, so the next one says it too, and nothing is kept of the failure.
The docs of a page or task whose text couldn't be read again are made anew by the next search (`DocFile.unread`, `SearchDoc.unread`), as they may lack words; a task's tokens made without its text are kept under no key, in the index file or in memory, so a start doesn't take them either.
The log names each page once in a run of Zonewiki (`Shared.SaidUnread`), each task file and registry once while it lasts, whichever reader met it, and again after it could be read (`taskfiles.saidUnread`; a space's unlisted task folder `Tasks.unreadOwners` too).

**The web says it in one line**, "A part of the wiki couldn't be read just now, so some results may be missing.", beside what was found and beside "No results found.":

- `/search` under its heading, the search dialog above its results (`#modal-part`, a `role="status"`, so a screen reader reads it out) and the Notes page's filter above the notes.
- The dialog and the filter learn it from `/api/search`'s header `Zone-Search-Part: 1` (`saySearchPart`); its JSON stays as it is, and no header comes where nothing is missing. The line goes with the next search that lacks nothing. In the dialog results and line change together, once the whole answer is read, and an answer that failed shows neither. A refused search (`ErrPartUnread`) has the header too: the dialog then shows the line and no results.
- It is asked once every text shown was read (`Server.searched`). **Unlinked only** finds no tasks, so it isn't told of tasks; a page that can't be read may link to any other, so there it is told whatever `is:` and `in:` keep (`AllBacklinkCounts`' error).
- `/api/pages-list` has the header too where the links of a page the asker sees couldn't be counted: the dialog shows the line while its page list goes by those counts, with Unlinked only or sorted by Most linked, until the list is loaded anew, when the dialog is next opened or with the next page view.
- In sharing mode a page that can't be read isn't told of where a tag could say that it isn't for sharing (`noshare`, `HiddenPage`), as its tags are unread too.
- `TestTheWebsSearchSaysWhatItLeftOutToWhoSeesIt`.

## Ranking

### The numbers

In `go/internal/textsearch/search.go` unless said otherwise:

- BM25 with `k1 = 1.5` and `b = 0.75` (`bm25K1`, `bm25B`); a term's IDF is `ln(1 + (N − n + 0.5) / (n + 0.5))`.
- A query word counts with weight 1 where a doc has it (as its stem),
  0.8 for each word it starts (`prefixWeight`; only for query words of 3 characters or more),
  and, only when it has neither, 0.5 for each of up to 3 close typos (`fuzzyWeight`; words of 4 characters or more, difflib's ratio at least 0.8, `closeMatchesIn`).
- A title's words count 3 more times (`TitleWeight`), a slug's words once.
- With semantic search:
  each ranking goes 30 deep into the fusion, or as deep as the list asked for (`fuseDepth` in `go/internal/search/searchrank.go`), fused with `rrfK = 60`;
  sections longer than 800 characters are split at paragraphs (`semantic.MaxChunkChars` in `go/internal/semantic/embed.go`);
  the model reads at most 512 tokens and gives vectors of 768 dimensions (`maxTokens`, `embedDim` in `go/internal/semantic/embed_model.go`);
  its floors are 0.25 for search and Related pages and 0.3 for tasks (`thresholds` in `go/internal/semantic/embed.go`; 0.4 each for a model without its own).

### Scoring fast

The index keeps an inverted index (`postings`: term → docs), so a search scores only the docs containing its terms, ties in document order.
Prefix expansion bisects the sorted vocabulary;
typo matching (`CloseMatches`) skips a candidate whose `real_quick_ratio` or `quick_ratio`, upper bounds of the difflib ratio, are under the cutoff, as Python does.
A search that wants only some documents (phrase hits, the sections of the pages shown, the query's filters) asks `SearchWhere`,
which scores only those and, for a short limit, keeps just the best few instead of sorting every hit: the same hits in the same order.
Matching words in a text for excerpts, highlights and section links (`matchSpans`) caches each text's split into words and stems
(`analyze`, with the distinct stems sorted for prefix bisection and grouped by length for fuzzy candidates)
and each word's fold and stem;
that was most of a search's time.

## Semantic search

Semantic search finds what a query means as well as the words it says (`go/internal/semantic`).
It is opt-in; unset, Zonewiki is keyword-only and nothing in this section runs.

### Turning it on

Set `ZONE_SEMANTIC_SEARCH=on` in `.env` (a local model, `jinaai/jina-embeddings-v2-base-de`, German + English; `off`, or unset, turns it off; any other value is logged and keeps it off).
The search dialog shows whether it is on (Search mode in `navigation.md`).

Set,
`run.sh` passes the setting as a build arg and the `Containerfile`'s `semantic` stage fetches the model's files at a fixed revision,
each checked against its SHA-256 (the same as `modelRevision`, `modelFiles`),
into `ZONE_MODEL_DIR=/opt/zonewiki-model`: the image grows by about 0.33 GB,
and the first search doesn't wait for a download.
That stage copies nothing from the repo, so its layer is rebuilt only when the model changes, not on every code change.
Without the container (a binary you built or downloaded) the model goes to `~/.cache/zonewiki/`, downloaded on first use (`downloadModel`, the same hashes); nothing else is needed.
A bad setting or a failing model (its files missing and not to be had, say) is logged (`[semantic] …`) and search falls back to keywords.

The model takes about 0.35 GB of memory once it is loaded (when the wiki is first embedded or searched), and up to about 0.4 GB more while it embeds a batch of long texts, which Go gives back afterwards.

### The model

It is the only model, and Zonewiki runs it itself: `modelEmbedder` (`go/internal/semantic/embed_model.go`) on `go/internal/encoder` (Running the model, below),
with its tokenizer in Go (`go/internal/tokenizer`, the model's `tokenizer.json`; it encodes a text's pieces only until it has 512 tokens, merges a piece's pairs from a heap, in n log n of its length, so a long unbroken word costs little, and keeps the tokens of at most 100,000 short pieces),
with its recipe (at most 512 tokens, the token vectors averaged, normalised, no query or passage prefixes),
and another model may need another recipe,
so there is no setting for one.
Until 2026-11 onnxruntime ran it (in the Python Zonewiki until 2026-10, with fastembed before that); the vectors are the same to seven digits (a cosine of 0.9999999 and more between the two),
and the cache keeps its name `fastembed:<model>`, so it stays valid.
`TestModelVectorsAreOnnxruntimes` holds the model to vectors onnxruntime gave, where the model's files are (an image with semantic search; skipped elsewhere).
(An Ollama backend existed and was removed as unused; it is in the git history.)

### Languages

The model knows German and English: it was trained on both, and on pairs across them,
so a query finds pages in either language, an English question a German page and the other way round, and a page mixing the two is understood as one.
The retrieval floor holds that (Measuring retrieval, below): a third of the sample wiki is German, and its questions are asked in both languages and across them.

Text in other languages gets a vector too, but a poor one: the model's vocabulary (61,056 word pieces) is built for German and English,
so other languages are cut into small fragments it has seen little of in training.
Their similarities are mostly noise, which the floors (Scoring by meaning) mostly drop, so such a page is found by its words alone, as it is with semantic search off.
That is said from how such models work, not measured: nothing in the retrieval floor is in a third language.
Keyword search works for every language (How words match).

Jina published models of the same architecture for other pairs, Spanish and English (`jina-embeddings-v2-base-es`) and Chinese and English (`jina-embeddings-v2-base-zh`);
`go/internal/encoder` should run them with their own weights and tokenizer, untried (the Chinese tokenizer may need more than ours does).
A model for many languages (jina-embeddings-v3, multilingual-e5) is another architecture, and larger.

### Running the model

`go/internal/encoder` is the model's network in Go: a BERT encoder with ALiBi attention (a bias by distance in place of position embeddings) and a gated GELU feed-forward (JinaBERT),
12 layers of 768 dimensions.
No runtime or library is loaded and nothing is linked: the binary is built without cgo, and semantic search works in every build, the release binaries included.

- **The weights** come from the model's `model.safetensors`, the file its authors publish them in and whose hash is pinned (`safetensors.go`: a JSON header saying where each tensor's bytes are).
  The file is never in memory as a whole: a tensor is read a megabyte at a time into what the model keeps (`Load`), so loading takes little more memory than the loaded model.
  A header that points outside its file, or says a shape its bytes aren't, is refused when the file is opened.
- **Float16**: the file's weights are float16, and the model keeps them so (`half.go`), half the memory of float32.
  A product widens the piece of a matrix it is about to use, exactly, into a buffer that stays in the first cache (`widen`, `gemm`), once for all the rows that go past it, so it costs next to nothing.
  (The ONNX export of the model, which onnxruntime ran, holds the same numbers as float32, at twice the size.)
- **The arithmetic** is nearly all matrix products, done in vectors with Go's `simd` package (`kernels_simd.go`): AVX-512, AVX2 or NEON, whichever the machine has, chosen when it runs.
  That package is an experiment of Go 1.27 (`GOEXPERIMENT=simd` at build time), which both Containerfiles set.
  A build without it (a plain `go build`) has the same arithmetic in loops (`kernels_plain.go`): the same vectors within rounding, many times slower, and the log says so when the model loads.
  `./run.sh test` runs the package's tests both ways.
- **A product** `c = a·B` has `B` (a layer's weights, packed once when loaded; a head's keys and values, packed per layer) laid out in the order the kernel reads it (`packed`, `gemm` in `matmul.go`),
  and is cut into jobs for all CPUs (`product`).
- **Memory**: the weights (0.31 GB) are outside Go's heap, in memory mapped from the system (`arena_mmap.go`, on Linux and macOS; in the heap elsewhere),
  since the garbage collector lets a heap grow to twice what is live in it: with the weights there, as much garbage again could pile up beside them, from whatever the server does.
  A forward pass's working memory (up to about 170 MB) is a `workspace`'s, kept for the next batch in a pool that lets go of it when the server is idle (`workspace.go`).
- **A batch's texts** go through the linear layers together, at most 2048 tokens at a time (`batchTokens`), and each attends to its own tokens only (`attention.go`),
  so no text is padded to another's length and a batch's result is each text's alone, bit for bit.

Go's `simd` package may change with a Go release, since it is an experiment: the package's tests (the kernels against plain loops, `exp` and GELU against `math`'s, a batch against each text alone, a pass in a workspace left full of NaN) and the retrieval floor say whether an update kept the vectors.
Where its speed and memory were measured is the commits' messages (`git log go/internal/encoder`).

### Chunks

Each page is split at its headings, as the markdown parser finds them (`semantic.ChunkSections`, `render.HeadingsIn`: setext and indented ones too, not those in code, comments, quotes or lists), long sections further at paragraphs (`maxChunkChars`).
Each chunk is embedded as `title\nheading path\nbody`, the path being the heading after the ones it sits under (`Problems › Windows`, `semantic.ChunkText`): a section headed "Windows" or "Next steps" says little on its own.
The BM25 section index (`PageChunks`) keeps the section's own heading
(with the path in its tokens too, every parent word repeated across sibling sections cost keyword ranking on a test set: `./run.sh eval`),
and `search_wiki` shows the path (`Page › Problems › Windows`);
the anchor stays the section's own heading's.
`SemanticText` drops the frontmatter block, the H1 and the embeds whose words don't depend on the reader, the `[[tasks: …]]` directives (`Kinds.Strip` of the kinds not `ForReaders`; markup, not content: pages holding only a task list embed came out as each other's closest match) and puts tldr and tags first.

**Tasks** are embedded too, one vector each, from their search text (title, description, comments, `#tags` and list; `semanticTasks`, the index's tasks function, started in `main` once the task files are set up),
keyed by a hash of it in the same cache (`"tasks"`: owner and id → hash, so neither of two owners' tasks of one id is ranked by the other's text: `semTaskKey`), so only new or edited tasks are embedded.
A task whose text, read for its vector, isn't the hash's (its file couldn't be read, or changed meanwhile) has none until the next sync (`wantTasks`).

### The vector cache

No vector database.
Vectors are in memory and cached in `$ZONE_DATA/.zone/index/embeddings.json` (rebuildable, listed in `.git/info/exclude` so it never shows as uncommitted; `IterPages` skips hidden dirs).
The cache is content-addressed (chunk text hash → vector) and per model: editing one section re-embeds only that section, a model change starts over.
A page is read again when its stamp (the store's, as the search's docs) differs from the one the cache has, a hand edit that keeps the file's time too; a cache from before stamps reads every page once and keeps its vectors.
A sync whose listing of the pages failed as a whole keeps the index as it is.

**Which pages refer to tasks**: the cache says of each page whether the file its chunks were made from had a `[[task:…]]` (`task_refs`; Who searches what).
A cache that doesn't say so (an earlier Zonewiki's) keeps its vectors, and every page is read again for it, as for another chunking.

**Chunking version**: the cache records how its pages were chunked (`chunking`; raise it when what a chunk's text is changes).
A cache of another chunking keeps its vectors (keyed by text, so still right where a text didn't change) but re-chunks every page;
otherwise a page not edited since kept chunk keys retrieval's sections no longer have, and its meaning hits were dropped.

### Freshness

A background thread (`start`) syncs at startup and whenever a search or page view pokes it; requests never wait for embedding, they query what is ready.
A deleted page is filtered out by the caller (`known=`) before the worker catches up.

### Scoring by meaning

Brute-force cosine similarity, a page scoring as its best chunk.
The vectors are rows per index generation and a query is one pass of dot products.
`scored` scores all sections and tasks for a query once per generation and keeps the last 32 queries' scores, so one search (pages, tasks, section links) scores each vector once.
Hits below a per-model floor (`thresholds`: search, related, tasks; measured on a test wiki; `semantic-min-score` in the settings file overrides the search one, `searchFloor`, also on a reload) are dropped,
since vector search otherwise "finds" something for any query.
Tasks have their own, higher floor (0.3 for the default model): short texts let nonsense score higher ("xqzt blorf" reached 0.27 against a task title).

### Hybrid ranking

`RankedDocs` merges the BM25 list and the semantic list (page hits and task hits, ordered by similarity together, `BySimilarity`) by reciprocal rank fusion
(`Fuse`, `rrfK = 60`, ranks only, so the two score scales never need normalising).
Then two rules, both in `Hybrid`, in the browser's search, `search_wiki` and `search_tasks`' query alike:

| Query | Is | Its results |
|-------|----|-------------|
| At most 3 words (stopwords counted) | A lookup | Docs holding every word first, in BM25 order; the rest in fused order, those found by meaning alone only above the lookup floor |
| Longer | A question | Fused order, ties by meaning |

A page found only by meaning gets its most similar section as excerpt and link target (Results open the matching section), since it has no word to mark.
The fusion's constant, its depth and a weight for the meaning ranking were measured (`./run.sh eval`) and left as they are: other values gained nothing.
Zonewiki's floor holds both rankings to what they find (Zonewiki's own floor below, `tests/retrieval/README.md`).

#### Ties

**Ties go by meaning for a question, by BM25 for a lookup** (`Hybrid`): each by the ranking that kind of query trusts.
Ties are common, since the fusion knows ranks alone:
two docs whose ranks are swapped between the rankings (first and second, second and third),
and the best doc by words alone against the best by meaning alone.
A question's words are in many docs in an order that says little, while meaning puts the answer first more often:
a page's sections that each hold one word of the question come by words in the order of their lengths, by meaning the ones that answer it ahead.

#### A short query is a lookup

A lookup (`lookupWords`: at most 3 words, stopwords counted): when docs hold every word of it, its results start with those, in BM25 order, and the rest follow in fused order.
Holding a word (`HaveAll`) is by its stem or as the start of a word, as search finds it;
a close typo, which search falls back on, doesn't count ("Ferien" isn't in a doc that says "serien"), so a query matched only by typos keeps the fused order.
Fusion goes by ranks alone, so the doc most similar to the query came as high as the doc saying it most,
and a lone word or name is about as similar to any text as nonsense is:
"seccomp" gave the one page with the word and then guesses,
"leave" a guess between every two pages with the word, and the pages that were also among the guesses on top.
A longer query is a question and keeps the fused order: any doc holds some of its words, and meaning finds the answer (docs with all of a question's words first lost answers on a test set, `./run.sh eval`).

#### The lookup floor

After a lookup's word matches, a doc found by meaning alone follows only when it is at least this similar (`lookupFloors`, `semantic.Index.LookupFloor`: 0.4 for the default model, and never under the search floor).
No score tells a guess from a find in general: the best guess for a nonsense word can score higher than a question's answer, in absolute terms and against the query's other scores alike (a floor of mean plus some deviations was tried).
For one or two words it does well enough: a translation or synonym scores above the guesses ("Urlaub" finds the note saying "vacation").
A lookup of words the wiki doesn't have keeps every meaning hit over the search floor: they are all there is.

### Related pages

Each page's vector is the mean of its chunks; `Search.RelatedPages`, for the page view and `read_page` alike, lists the nearest above the related floor.
A page with little prose (under `semantic.RelatedMinChars`, 100 letters and digits outside links: `proseChars` ignores `[[wikilinks]]`, link labels and bare URLs) neither gets a list nor appears in one.
That covers near-empty pages, whose vector is little more than their title, and hubs that are only lists of links (like the index), whose vector averages everything they link to; their neighbours were noise.
Search still finds them.

### Related to a text

`semantic.Index.RelatedToText` does the same for a page's text the index doesn't have yet (MCP write_page names the pages closest to a new page):
its sections are embedded at once, the ones the cache knows reused, and their mean compared like a page's.
Little prose or a failing model give nothing.

## The index on disk

The base of each index of the shared place's docs (`go/internal/textsearch/indexfile.go`),
pages and sections,
is a file,
`.zone/index/pages.idx` and `.zone/index/sections.idx` for its pages,
`tasks-pages.idx` and `tasks-sections.idx` beside them for its tasks and the pages that say tasks' titles (each index ranks tasks with its docs, so each has the tasks' words)
(where a place's index is kept is `PlacePath`'s to say: the shared place's there, a group's in A group's index files, a user's own in memory;
a place without docs has no index and writes no file, the shared place too, in a wiki where every page and task is a user's or a group's; a file of the shared place that an earlier start left stays and is read by no one),
mapped into memory read-only (`syscall.Mmap`; where there is none, as on Windows, read into memory),
so it isn't in Go's heap and the kernel can drop its pages and read them again.
With each doc's tokens it holds its text squashed, so a phrase (`phraseFirst`, a quoted query's filter) is checked in the mapping (`TextHas`) without reading or folding anything; the kernel can drop those pages too.
Where no file can be written, the index stays in memory.
The files are rebuildable data in `.zone/`, so not in git (`.git/info/exclude`) nor in `storage-max`;
with the texts they hold about twice as many bytes as the markdown (the pages' text and the sections' again).

### Writing and reading it

A rebuild writes it straight from the docs (`WriteIndex`, holding only the postings meanwhile, coded as uvarints; the texts go to the file as they come) to a temporary file beside it, flushed and renamed into place, then maps it.
A mapped file is never written to, so a search still reading the old one goes on reading it;
the mapping is undone once nothing holds it, and nothing read from it points into it (terms, postings and keys are copies, texts are only searched).
The file has a version and a checksum, and its terms and postings are checked when it's opened:
one Zonewiki can't read (another version, cut short, damaged, or not as the writer makes them) is built again, with a log line.

### A start without a rebuild

Each doc has a key in it, a hash of what its tokens are made from (`DocKey`; raise `indexKeyVersion` when that changes):
on a start, the docs whose key the file has get their numbers back and the others are changes, as after an edit, so a start doesn't build the index (past `MaxChanges` it does).
With each doc the file keeps what makes the doc again (`DocMeta`: its slug, title, tags, mtime, its file's stamp, which section it is; `MetaVersion` 2, so a file from before stamps is read as none and written anew once),
so a start makes the docs of the pages whose stamp is still the one there from the file (`seedPageDocs`, `seedChunkDocs`) and reads none of them:
its first search only lists the pages (a page with `[[task:…]]` is read, once: its doc and its sections depend on the tasks too).
A page's sections are told from the sections' file, and whether they are a page's with `[[task:…]]` from what the pages' file says of that page (`seededPages`).
A doc whose file changed while a rebuild read it is written under no key, so a start doesn't take its tokens for the doc.

A doc of a file that no doc claims, gone, changed or another place's since (a page edited, deleted or moved to another space while Zonewiki was down), is left out of every search and of what a search counts, as after an edit, until the file is written anew.

A rebuild with its base in a file merges from it (`MergeIndex`): the docs the file has bring their postings, lengths, texts and metas along, only the others are read and tokenized,
and the file is the very one a rebuild from scratch would write (a test compares their bytes);
docs in another order than the file's (a task moved in its list) keep their numbers, and equal scores go by the order now (`reordered`).

### A group's index files

A group's docs are in files of the group's own, in its folder `.zone/index/spaces/<group>/`:
`pages.idx` and `sections.idx` for the pages in `<group>/`, `tasks-pages.idx` and `tasks-sections.idx` for its lists' tasks and its pages that say tasks' titles (each index ranks tasks with its docs, so each has the tasks' words).
They are index files like the shared ones (the same format, written, merged, mapped and checked the same way, readable by Zonewiki's user alone),
made when a member first searches and written anew when the group's changes pass `MaxChanges`.
The shared files have nothing of a group, and a group's files are opened for its members' searches alone (`PlacePath`, `PlaceDocs.prepare`),
so a group's words stay out of everyone else's ranking and typo matching as they do in memory (Who searches what).
A start finds them as it finds the shared ones (`startFiles`, which asks `PlacePath` where each place's files are, the shared place's and each group's, a group no one is in any more included while its folder of index files is there; `seedPageDocs`; every file is opened once, a place's tasks' too): a member's first search reads no page of the group that hasn't changed since,
and nor does anyone else's (the group's docs come from the files' metas for every search, since listing the docs comes before asking who sees them).
A phrase is checked in a group's file as in the shared one (`TextHas`).
The files of a group whose pages or tasks are gone (the group removed or renamed, the folder emptied, users turned off) are removed at the next search, and at a start whatever is there for no group's docs (`sweep`).
Only a folder there is a group's (`groupIndexDirs`): a link among them, which Zonewiki never makes, is removed at a start, itself and nothing it points to (not where the index files are only read: Read-only, below), so no index is read, written or removed through one.
A link put there while Zonewiki runs, or one it cannot remove, is followed neither: before a group's file is opened, written or removed its folder is looked at (`throughLink`), and while that is a link the group's index is kept in memory; a group whose folder was a link when its docs were first searched has it there until the next start.
What is one user's own (their private pages and private tasks) has no file: it is small, and a file per user would put their private words on disk a second time for little.

## Measuring retrieval

`zonewiki eval` (`go/eval.go`) measures how well `search_wiki`'s retrieval (`Retrieve`, sections rather than pages) finds the answers in your own wiki,
so a change to chunking, ranking or the model can be judged by numbers rather than by feel.

### The questions

The questions are a JSON file you write, by default `_eval/retrieval.json` in the wiki (a `_` folder: not a page, not searched, versioned with the wiki): a list of `{"q": "question", "expect": [target, …], "note": "…"}`.
A target is a page (`people/alex`), a section (`people/alex#current-projects`, the anchor in the section's URL; `####` and deeper have none) or a task (`task:<id>`).
Phrase questions the way you'd ask them, not in the page's words, and mix kinds: paraphrases, exact ids and names, German and English, sections under generic headings.
Targets that name nothing in the wiki (a typo, a renamed page) are listed before the report.

### Running it

`./run.sh eval [FILE]` (a path in the wiki, extra args go to `zonewiki eval`, e.g. `--k 5`) builds the app image with semantic search as `ZONE_SEMANTIC_SEARCH` says, as `up` does, and mounts the wiki read-only.
Without a container: `ZONE_DATA=~/zonewiki go/zonewiki eval FILE` (the model is downloaded on first use).
Tasks are results as in `search_wiki`.

### The report

Per mode (`keyword`, BM25 alone; `Hybrid`, fused with semantic search when `ZONE_SEMANTIC_SEARCH` is on): hit@1, hit@3, hit@k (default 8, `search_wiki`'s default limit) and MRR (mean of 1/rank, 0 when not found).
A question is found at the rank of the first result matching one of its targets; a page target matches any of its sections.
Then the questions not ranked first in every mode, with their rank per mode (`-` = not in the top k).

### The query log

With `query-log = yes` in the settings file (off by default), `search_wiki` appends each query to `.zone/queries.jsonl` (`LogQuery`),
one JSON line: `at` (local time), `q`, `under` when given, and `results`, what it found as targets (`slug#anchor`, `task:<id>`, `ResultTarget`).
In `.zone/`, so never in git, and readable by Zonewiki's user alone (0600); past 1 MB (`QueryLogMax`) the file moves to `queries.1.jsonl`, replacing the one before.
A write that fails is logged (`[queries] …`) and doesn't fail the search.
Only `search_wiki`: the browser's search runs as you type, so its queries are fragments.

### New questions from the log

`./run.sh eval FILE --new` (or `zonewiki eval --new FILE`) prints the logged queries FILE doesn't have yet (case and spacing ignored), newest first, each once,
as stubs `{"q", "expect": [], "results"}`, separated by commas to paste into FILE's list.
`results` (the first 5) is what the search found then: a hint for `expect`, not the answer.
A question whose `expect` is empty is skipped, and the report counts them, so stubs can sit in FILE until you fill them in.

### A floor

`--floor FILE` gives the least each mode must reach, a JSON file `{"keyword": {"hit@1": 44, "hit@3": 51, "hit@8": 56, "MRR": 0.70}, "hybrid": {…}}` (the hits as counts of questions).
After the report the command says what is under its floor and exits 1, or "No mode is under its floor."; what is above is listed too ("raise it …, so it is kept").
A mode with a floor that didn't run (hybrid without its model) is under it,
and so is a run with a target that names nothing: its question would count as not found, and lower the numbers unseen.

### Zonewiki's own floor

`tests/retrieval/` (its `README.md`) holds a sample wiki (54 pages and 12 tasks of a made-up household and the bike workshop in its yard, a third of it German: projects, recipes, how-tos, meeting notes with the same headings, tickets with ids, people),
68 questions (in other words than the page's, by id and name, German and English, and across the two)
and `floors.json`, set to what was measured.
So a change to chunking, the tokens, the ranking or the model that loses an answer fails:
the keyword ranking in `./run.sh test` (`TestRetrievalHoldsItsFloor`, no model needed; it fails as well when the ranking got better than its floor, until the floor is raised),
both rankings in `./run.sh retrieval` (the app's image with the model; CI's `retrieval` job).
Both measure with `zonewiki eval --sample tests/retrieval/wiki`: the sample is a new wiki's files, no wiki (no `.zone/format`, no repository in `main/`), so the command copies it into a temporary folder, makes the copy a wiki as `--init` makes one (`evalSample` in `go/eval.go`) and removes it after, stopped by a signal too; the checkout is only read.
A folder that holds anything beside `main/`, or a history in it, is refused.
The floor says what search does, not what it should.

### Read-only

The semantic cache is read from the wiki (`.zone/index/embeddings.json`), sections changed since are embedded into a temporary copy, never written back (`SemanticFromEnv`, the index without its worker).
The keyword indexes' files are read, never written: a rebuild stays in memory (`WriteIndexFiles`).
