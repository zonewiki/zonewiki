# Search

One search finds your pages, notes and tasks, by title and by what they say.
This page covers the search dialog, the full results page, the search syntax (phrases, tags, dates, kinds and places, leaving words out) and who finds what.
Search is also the quickest way to jump to a page you know.

## Open the search

Press `Ctrl+P` (`⌘P` on a Mac), or click **Search** at the top right.
On a phone, tap **Search** in the tab bar.
`Esc`, or a click outside the dialog, closes it.

## Jump to a page

With nothing typed, the dialog lists your pages, most recently edited first.

### Recently visited

Above your pages, under **Recently visited**, are the pages you opened last in this browser tab, the latest first, without the one you're on (a folder's list or a view of tasks among them).
The first is highlighted, so `Ctrl+P`, `Enter` takes you back to where you just were.
Home, **Tasks**, **Notes** and your private home aren't listed there: the [module switcher](navigation.md#the-module-switcher) has them.
They're yours alone: who signs in next in the same tab doesn't see them.
Typing anything hides them; they don't show with **Unlinked only** either.

### Sort and filter the list

Above the list:

| Control | Does |
|---------|------|
| **Sort by** | **Recently edited**, **Title A–Z**, **Title Z–A** or **Most linked**. Zonewiki remembers your choice. |
| **Unlinked only** | Shows only pages no other page links to: good for finding pages that got lost. |

The other filters are for searching: see [Filter by kind and place](#filter-by-kind-and-place).

**Changes** and **Deleted Pages** are pinned at the top of the list (see [History and undo](history.md)).
**Tasks**, **Notes**, **Help** and **Import pages** are found by typing their names.

## Search as you type

Type a few letters, and the list narrows to pages whose title or file name matches.
A few letters of each word are enough: `gard sh` finds "Garden shed".
With several words, each must match a word of the title.

A moment later, **Content matches** appear below: pages, notes and tasks whose text matches, each with a short excerpt and the matching words marked.

| Key | Does |
|-----|------|
| `↑` `↓` | Move through the titles and the content matches |
| `Enter` | Open the highlighted result |

On a wide screen the dialog shows the highlighted result next to the list, scrolled to the part that matched, so you can check it before you open it.

The dialog shows 15 content matches.
When there are more, click **All results →** for a page with up to 50 and a count.

A long file name next to a title is cut at its start, so you still see the whole title and the end of the name.

## Filter by kind and place

Under the search box:

| Filter | Shows |
|--------|-------|
| **All** · **Pages** · **Tasks** · **Notes** | Everything, or only pages, tasks or notes |
| **Where**: **Anywhere**, **The main space** (or its title), **🔒 Private**, **🔒** a private space, **👥** a space | Only what is in the main space, only your private things, only one private space's, or only a space's (not in sharing mode) |

A filter writes itself into the search box: click **Tasks** and `is:task` is added to your words, pick **👥 dev** and `in:dev`.
You can type these yourself too, and the filters follow what you type.
Click **All** or pick **Anywhere** to drop the filter again.

With only a filter and no words, such as `is:task in:dev` or `is:open`, you get everything that matches, newest first.
`is:open` and `is:done` aren't chips: type them, as in `invoice is:open`.
The filters only narrow what you can see anyway: a space you're not in finds nothing.

## Search syntax

Words find pages and tasks that have any of them.
Those with more of your words, and with the rarer ones, rank higher.
Add these to narrow a search down:

| Type | Finds | Example |
|------|-------|---------|
| words | Pages and tasks with these words | `roof repair` |
| `"phrase"` | The words together, in this order | `"next steps"` |
| `-word` | Leaves out what contains the word | `garden -shed` |
| `-"phrase"` | Leaves out what contains the phrase | `-"next steps"` |
| `#tag` | Only pages and tasks with this tag | `#recipe` |
| `-#tag` | Only those without the tag | `#work -#done` |
| `edited:` | Edited in that year, month or day | `edited:2026-09` |
| `after:` | Edited on or after that date | `after:2026-07-01` |
| `before:` | Edited before that date | `before:2026-08` (July and earlier) |
| `-edited:` | Not edited then | `-edited:2026` |
| `-after:` `-before:` | The same as `before:` and `after:` | `-after:2026-07-01` |
| `is:` | Only pages, tasks or notes: `is:page`, `is:task`, `is:note` | `roof is:task` |
| `is:open` `is:done` | Only open tasks, or done ones (won't do counts as done) | `invoice is:open` |
| `in:` | Only what is the main space's, private (all your private spaces), one private space's or a space's: `in:main`, `in:private`, `in:private/journal`, `in:dev` | `budget in:dev` |
| `-is:` `-in:` | Leave out that kind, status or place | `garden -is:done` |

You can combine them: `budget #work after:2026-09 -draft in:dev`.
The full rules are in [the spec](../spec/search.md#query-syntax).

### Dates in a search

A page's date is when it was last edited.
A task's is its last activity: when it was made, changed, commented on or completed.
A date can be a year (`2026`), a month (`2026-09`) or a day (`2026-09-15`).
A search of only dates, such as `edited:2026-09`, lists everything from then, newest first.

### Tags in a search

A page's tags are the ones in its frontmatter, the `tags:` line at its top (see [Frontmatter](pages.md#frontmatter)).
A task's tags are its `#tags`.
Case doesn't matter: `#Work` and `#work` are the same.

## How words match

You don't have to type a word exactly as the page has it:

- **Case and accents** don't matter: `muller` finds "Müller".
- **Word forms** match each other: `running` finds "runs" and "run".
- **The start of a word** is enough: `garde` finds "garden".
- **Typos** are forgiven when nothing matches exactly: `gardn` finds "garden".
- **Small words** like "the", "is" and "in" (in English and German) are ignored, so you can type a question as a sentence.

A title counts more than the text, so a page named after your words comes first.
A page's file and folder names count too, once, as if the text said them.
A page that has your words as a phrase, in this order, moves to the top.

The words of a link's address, the `(url)` part of `[text](url)`, are not searched; the link's text is.

For the full rules, see [the spec](../spec/search.md#how-words-match).

## Search by meaning

Search can find pages by what they mean as well as by their words: "restart the router" finds a page that says "reboot the Wi-Fi box".
It understands German and English, also across the two, so an English question finds a German page.
Other languages are found by their words only.

It is on when whoever runs Zonewiki has turned it on (how: [Semantic search](../spec/search.md#semantic-search)).
The search dialog says which way it searches, right of its controls:

| It says | Means |
|---------|-------|
| **Keywords + meaning** | Results are found by their words and by meaning |
| **Meaning: indexing…** | Zonewiki is still reading the wiki for meaning, after it was turned on or after many changes; until then, by words |
| **Keywords only** | Search by meaning is off, or doesn't work (the log says why) |

With it on, a page also shows **Related**: up to five pages closest to it in meaning, leaving out those it already links to or that link to it.

## Read the results

Under each result's title is a short line telling similar results apart:

| Result | The line says | Example |
|--------|---------------|---------|
| A page | Its folder, when it was last edited and by whom | `projects/garden · edited 2026-10-02 by anna` |
| A task | Its list and its status | `Tasks › shopping · done 2026-05-01` |

When an AI assistant made a page's last change, the line says so: `by anna through Claude`, with the assistant's name as it gave it, `by anna's assistant` where it gave none, or `by an assistant` for a change made before your wiki was named.
The line names nobody for a change that isn't committed yet (see [History and undo](history.md#every-change-is-a-commit)), nor for Zonewiki's own changes.
On a public wiki, visitors see whether an assistant or a visitor made the change, but no one's name.

The line also says whose a result is:
a 🔒 for your private pages and tasks (`🔒 Private/ideas · …`, `🔒 Tasks › …`),
a 👥 and the space's name for a space's pages (`👥 dev · …`) and for the tasks of a space's list.
What the main space holds has no sign.

### Open a page result

A page result opens at the section that matched, not at the top of the page.
The words you searched for are marked on the page, and a bar at the bottom (at the top on a phone) says how many there are, such as "2 of 5".

| Key | Does |
|-----|------|
| `n` | Next match |
| `N` | Previous match |
| `Esc` | Remove the marks |

You can also use the bar's ↑, ↓ and × buttons.

### Open a task result

A task result opens Tasks, on the tab and list the task is in, with the task selected and briefly highlighted.

## Who finds what

Search only ever shows you what you may see:

- your private pages, notes and tasks are found by you, and by nobody else;
- a space's pages are found by its members, and by nobody else;
- what you can't see doesn't affect your results in any way, not even their order.

An admin finds no more than anyone else: not other users' private pages, and not the pages of spaces they're not in.
[Teams](teams.md) explains private pages and spaces.

### Search while sharing your screen

In [Sharing mode](navigation.md#sharing-mode) the search dialog lists nothing until you type, so no recent page names show on screen.
Pages marked as not for sharing are left out of the results altogether.

## Search your notes only

The **Filter notes…** box on the Notes page searches your notes and nothing else, with the same syntax.
See [Notes](notes.md#find-a-note).
