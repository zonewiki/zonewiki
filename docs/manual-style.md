# How the manual is written

Read this before changing `docs/manual/`.
The manual is for people who use Zonewiki (and, in `self-hosting.md` and `your-data.md`, who run it), never for whoever builds it: the full rules are in the spec.

## What goes in

- **The task first.** Per section: what it is (one line), how to do it (steps, or a short list), then what to know.
  Numbered steps for a procedure of three steps or more, and only for steps: a consequence is a sentence after the list.
- **Not the edge cases.** Failure paths, error handling, races between two people, server internals, CSS breakpoints and HTML details stay in the spec.
  A section that leaves rules out ends with one link: `The full rules: [Title](../spec/<file>.md#anchor).`
  At most one spec link a section, at its end.
- **Keep what users trip over:** who sees what, what is deleted or can't be undone or restored, what asks first or has no way back.
- **No version history** (an earlier release, an upgrade, "from before November 2026") outside `self-hosting.md`.
- **One home per topic.** Elsewhere, one sentence and a link:

  | Topic | Home |
  |---|---|
  | keyboard shortcuts (full list) | `navigation.md` |
  | sidebar, top bar, user menu, Updates | `navigation.md` |
  | page view, links, frontmatter, uploads | `pages.md` |
  | editor, Markdown, mentions, Tell… | `writing.md` |
  | history, Changes, undo, watching pages | `history.md` |
  | tasks, lists, assigning, news about tasks | `tasks.md` |
  | users, spaces, groups, roles, moving a page to other readers, share links, notifications | `teams.md` |
  | who may change guides | `wiki-guide.md` |
  | commands and settings | `self-hosting.md` |
  | the data folder, backups, export | `your-data.md` |

## How it reads

- Plain English, short sentences: subject, verb, object; one idea a sentence; "you".
- No inverted subjects ("Who doesn't see the space reads …" → "People who can't see the space see …"), no "neither" doubled ("an admin neither" → "not even an admin").
- Say a condition once per page ("only shown once someone else uses the wiki"), not in every row.
- No spec terms: "a wiki without users yet", not "a wiki not named yet".
- "they" for a person in an example, never "he" or "she".

## How it looks

- UI labels in **bold**, exactly as the UI writes them; a Settings tab as **Settings › Notifications**.
- Keys in code: `e`, `Ctrl+S`, `g` then `h`, `Esc`.
- Paths, file names, syntax and settings in code.
- Tables for four or more parallel items, lists otherwise.
- Callouts (`> [!WARNING]`, `> [!NOTE]`, `> [!TIP]`) only for real warnings.
- A page opens with its title and one to three lines on what it is for.
- A sentence a line, as everywhere in `docs/`.

## Headings are anchors

Other pages, the spec, the Go code and the tests link to headings (`tests/test_help.py` checks every link).
Rename one only with every link to it, and keep them unique in a page.
A heading whose anchor is also an element id of Zonewiki's own pages (`go/internal/render/elementids.go`, such as `private-spaces`) gets a prefix: don't link to it.
