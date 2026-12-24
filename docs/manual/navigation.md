# Getting around

How to move around Zonewiki: the sidebar, folders, the buttons at the top, the phone's tab bar and every keyboard shortcut.
Also: showing your screen to others, presenting, printing, dark mode and the phone's home screen.

## The sidebar

On a computer, the sidebar at the left of every page has:

- the green Z and **Zonewiki**, which take you home;
- **Search**, as `Ctrl+P` (`⌘P` on a Mac) opens it (see [Search](search.md));
- **Updates**, a bell, with how many things are new for you ([Updates](#updates));
- **Notes**, and **Private**, your private pages;
- **Spaces**: **Wiki** (or your wiki's title) and the spaces you're in;
- **Tasks**: **My tasks**, with how many are due, and the list you had open last; on the Tasks page, all your lists
  (until there is a task list, **All tasks** alone);
- at its foot your initial and your name, which open [the user menu](#the-user-menu).

A globe beside the logo says that the wiki can be reached from other computers.
Zonewiki's version is at the bottom right of the page, in a window wide enough for it.

Click a line to go there; the one you're in is shaded.
Click a heading, such as **Spaces** or **Tasks**, to fold what is under it, and again to open it.
Folded, only the line you're in stays, and **Tasks** shows how many are due.
Zonewiki remembers it in this browser.

**Private** and **Notes** carry a small lock: only you see what's in them.
A viewer has neither.

If you're in one space, its line carries the space's title and goes to its home page.
In several, up to five have a line each: the one you're in and the ones you opened last.
**All your spaces** under them opens a menu of every one, the ones you opened last first.

The button beside the logo, or `b`, collapses the sidebar to a strip of icons, and opens it again.
Zonewiki remembers it in this browser.
Point at an icon to see its name.

In a narrow window, and beside the editor's preview, the sidebar is always the strip.
The button then opens it over the page: `Esc` or a click beside it closes it.

With the keyboard, `Tab` reaches **Skip to the page** first, which goes past it.
On a phone the modules are in the [tab bar](#the-tab-bar-on-a-phone) at the bottom.

Once you have private spaces besides your private pages, they have a heading of their own, **Private spaces**: **Private** first, then up to five with a line each; with more, **All private spaces** opens a menu of them.
On the strip and on a phone, the icons **Spaces** and **Private** stand for all of these.
A menu with more than ten spaces starts with **Find a space…**: type part of a name, then `Enter`.

[Teams](teams.md) explains private pages and spaces.

### Pages that link here

When other pages link to the one you're on, a `← 3` chip at the end of the row says how many.
Point at it (tap it on a phone) to see which pages they are.
On a wide screen they're listed in the right-hand column instead, under **Backlinks**.

## A folder's pages

Above each page, the breadcrumb names the folders it is in, such as **The main space › Recipes › Cakes › Sponge** (your wiki's title, if it has one, in place of **The main space**).
A private page starts with a lock and **Private**, a space's page with two people and the space, such as **dev**.
Click a folder there to see what it holds, or the first crumb for the top folder.

The list shows the folder's folders first, each with how many pages it holds, then its pages, its `index` page first.
Each page has its title, the line that says what it is about, and the day it last changed.
You see only folders and pages you may see.

- **Sort by name · last edit** switches the order.
- **New page here** makes a new page in that folder, where you can write.
- **Move folder…** moves the folder, with everything in it, to a space you write in.
  When that changes who sees the pages, Zonewiki tells you first ([Moving a page to more or fewer readers](teams.md#moving-a-page-to-more-or-fewer-readers)).

The full rules: [The folder view](../spec/navigation.md#the-folder-view).

## The user menu

Your initial at the foot of the sidebar opens the user menu: **Changes** and **Watched pages**, **Settings**, **Admin** (for admins), **Help** and **Sign out**.
Where whoever runs your Zonewiki takes reports, there is also **Report a problem…**: write what went wrong, add a screenshot if you like, and press **Send**.
It goes to them by mail, not to the wiki's other users, and **What gets sent** shows what is added to your words.
A photo is sent with all its file holds, often the place it was taken too.

On a phone the bell and your initial are at the top right, on the same line as the breadcrumb: tap your initial for the user menu.
Search is in the tab bar there.

On a computer there are no "new" buttons: a new note is `c n`, a new task `c t`, and a new page comes from a link to it (see [Pages](pages.md)).

While you are the only one in the wiki, Zonewiki leaves out what is for working with others:

- a page's **Discuss…**;
- a task's **Follow** and **Tell…**, the **By person** view, the **Unassigned** line and the `@` key in Tasks;
- the **By** filter of Changes.

They come back once someone else uses the wiki, a viewer too.
**Assign…**, a task's **Assignee** field and the `a` key wait for someone you can give a task to, so not a viewer.
An admin alone finds **Invite people** on the empty home page.

Next to these buttons, a count of uncommitted changes may appear: pages changed outside Zonewiki, or not saved as a version yet.
[History and undo](history.md) explains what to do with them.

## The tab bar on a phone

On a phone, the modules and actions are in a tab bar at the bottom of the screen:

| Tabs | Do |
|------|----|
| **Wiki**, a space, **Private**, **Tasks**, **Notes** | Go to that module, as the [sidebar](#the-sidebar) does |
| **Note** | Write a new note |
| **Task** | Add a new task; in Tasks, a new task in the list you're looking at |
| **Search** | Open the search |

The bar hides while you type, since the keyboard needs the room.

![Zonewiki on a phone: a wiki page and the Open tab of Tasks, each with the tab bar at the bottom](../screenshots/phone.png)

## The Tasks counts

The number on the **Tasks** pill (and the phone's Tasks tab) is how many of your tasks are due today or overdue.
Point at the pill for the details, such as "Tasks: 5 for today · 1 overdue · 1 due today".

The pill goes to **My tasks**: your own tasks and the shared ones assigned to you.
Until there is a task list, and for a viewer, there is no My tasks: the pill goes to **All tasks**.
Once you open another list, it brings you back to that list instead, until you close the browser.
The counts are always of My tasks (a viewer's of **All tasks**), and update every minute.
See [Tasks](tasks.md).

## Updates

The **bell** in the sidebar, on a phone at the top right, says how many things are new for you, on every page.
Click it, or press `g` then `u`, to open **Updates**, the page that lists them.
It shows only the kinds of news there are, each heading with how many are unread:

- **Mentions on pages**: pages where someone [mentioned you](writing.md#mentioning-someone) or [wants you to see](writing.md#telling-someone-about-a-page), each with the line about you.
- **Pages you watch**: [watched pages](history.md#watching-pages) others changed, with who and how often.
  **What changed** shows everything since you last looked, in one view.
  If a line says that some pages you watch couldn't be read, their news show once Zonewiki can read them again.
- **Tasks**: tasks with news, such as one given to you, a comment or a mention ([News about your tasks](tasks.md#news-about-your-tasks)).

Opening something marks it read.
**Mark read** on a row marks it read without opening it; **Mark unread** makes it news again.
**Mark all read** clears everything, and **Undo** then brings it back.
When nothing is new, the page says **You're all caught up.**

## Keyboard shortcuts

Press `?` (or `Ctrl+/`) anywhere to see every shortcut in Zonewiki; `Esc` closes the list.
Single-letter shortcuts don't work while you're typing in a field.
Where it says `g` then `h`, press the two keys one after the other.

### Anywhere

| Keys | Does |
|------|------|
| `Ctrl+P` | Search pages |
| `?` or `Ctrl+/` | Show the shortcuts |
| `b` | Collapse or open the [sidebar](#the-sidebar) |
| `S` (Shift+s) | Sharing mode on and off |
| `g` then `h` | Go to the home page |
| `g` then `n` | Go to Notes |
| `g` then `t` | Go to Tasks (My tasks, or the list you were on last; All tasks until there is a list) |
| `g` then `a` | Go to All tasks |
| `g` then `u` | Go to Updates |
| `g` then `c` | Go to Changes |
| `g` then `p` | Go to your private home |
| `g` then `g` | Go to your space's home (in a space) |
| `c` then `n` | New note |
| `c` then `t` | New task in your Inbox |

### On a page

| Keys | Does |
|------|------|
| `e` | Edit |
| `]` / `[` | Next / previous section |
| `z` | Fold or unfold all sections |
| `p` | Present |
| `Enter` | Enlarge the image or diagram reached with `Tab`; then `+` and `-` zoom, `0` fits it, the arrows move it, `Esc` closes it |
| `Ctrl+Delete` | Delete the page |
| `n` / `N` | Next / previous search match |
| `Esc` | Clear the search matches |

### In the editor

| Keys | Does |
|------|------|
| `Ctrl+S` | Done |
| `F2` | Preview on and off (markdown editor) |
| `Ctrl+B` / `Ctrl+I` | Bold / italic |
| `Ctrl+K` | Link |
| `Ctrl+Shift+X` | Tick or untick a checkbox |
| `Enter` | Follow the `[[link]]` at the cursor; turn a selection into a `[[link]]`; in a list, start the next item |
| `Tab` | Indent, or expand a snippet |
| `/date`, `/time`, `/datetime`, then `Tab` | Insert today's date, the time, or both |

In the [visual editor](writing.md#the-visual-editor), also:

| Keys | Does |
|------|------|
| `Ctrl+Z` / `Ctrl+Shift+Z` | Undo / redo |
| `Ctrl+Shift+V` | Paste as plain text |
| `Enter` on a selected link to a page | Follow it |
| `Esc`, then `Tab` | Leave the text for the next control |

### In a presentation

| Keys | Does |
|------|------|
| `→` `↓` `PgDn` | Next slide |
| `←` `↑` `PgUp` | Previous slide |
| `e` | Edit this slide |
| `Esc` | Exit |

### In the search

| Keys | Does |
|------|------|
| `↑` `↓` | Move through the results |
| `Enter` | Open a result |

The search syntax (`"a phrase"`, `-word`, `#tag`, `edited:`, `after:`, `before:`, `is:`, `in:`) is in [Search](search.md#search-syntax).

### In Tasks

| Keys | Does |
|------|------|
| `c` then `t` | New task in your Inbox, starting today |
| `n` | New task in this list |
| `j` `k` or `↓` `↑` | Next / previous task |
| `Shift+j` `Shift+k` or `Shift+↓` `Shift+↑` | Select more along the way |
| `Shift+click` / `Ctrl+click` | Select a range / one more |
| `Ctrl+A` | Select every task shown |
| `Esc` | Hide the description and comments, then deselect |
| `Tab` / `Shift+Tab` | Next / previous tab |
| `o` | Order: manual, by due date, newest |
| `d` | Show as a list, a plan, by person or by list |
| `/` | Open the filter |
| `#` | Filter by a tag |
| `@` | Filter by a person |

These act on the selected tasks:

| Keys | Does |
|------|------|
| `Enter` | Edit |
| `Space` | Complete or reopen |
| `Delete` | Close as won't do |
| `l` `h` or `→` `←` | Show / hide the description and comments |
| `f` / `F` | Start today / tomorrow |
| `1` to `7` | Start on that day of the Plan board (`1` is today) |
| `0` | Unplan |
| `i` | Importance: high, low, normal |
| `t` / `T` | Add / remove tags |
| `m` | Move to a list |
| `a` | Assign |
| `Ctrl+Shift+↑` `↓` or `Ctrl+Shift+J` `K` | Move up / down in the manual order |
| `Shift+F10` or `Menu` | The task's ⋯ menu |
| `Ctrl+Z` | Undo the last action, while its notice shows |

`@` and `a` work only once someone else uses the wiki (see [Teams](teams.md)).

### In a task's dialog

| Keys | Does |
|------|------|
| `Ctrl+Enter` or `Ctrl+S` | Save the task or comment |
| `Tab` | Next field |
| `Enter` | In Tags (and Assignee): make a chip |
| `#word` | In a new task's title: a tag, never a list (the list is chosen in **List**) |
| `Alt+C` | Write a comment |
| `F2` | Preview the description |
| `Esc` | Cancel |

On a Mac, use `⌘` where it says `Ctrl`.

## Sharing mode

Sharing mode is for showing your screen to others, in a call or on a projector.
The page you're on stays as it is, but what would show *other* pages is hidden:

- Backlinks, Linked tasks, Related, Links to and Files;
- the Tasks counts, what is new on a task ("bob commented"), and the uncommitted count;
- the search dialog's lists (it shows nothing until you type);
- the names of your spaces: **All your spaces** opens the list of your spaces without a menu, search's **Where** offers no space, and the ⋯ menu has no **Move to space…**.

Press `S` (Shift+s) to turn it on.
A thin amber bar then runs across the top, with an amber **Sharing** button at the top right: click it, or press `S` again, to turn it off.
It stays on, also after a reload, until you turn it off.
Phones have no switch for it.

### Pages not for sharing

Some pages are hidden entirely in Sharing mode: by default, pages tagged `#noshare`.
They're left out of search, Notes and every list, a link to one is plain text, and opening one shows only "Hidden page".
Whoever runs your wiki can choose other tags or whole folders (see [Running Zonewiki yourself](self-hosting.md)).

## Presenting a page

Any page with headings can be shown as slides.
Choose **Present** in the page's **⋯** menu, or press `p`.

The page fills the screen, in larger type, and each `##` and `###` heading starts a new slide.
The first slide has the page's title and whatever comes before the first heading.
A counter and a progress bar show where you are.

Move with the arrow keys, `PgDn` and `PgUp`, or the mouse wheel.
Press `e` (or click ✎ in the corner) to edit the current slide's section; after you save, the presentation comes back at that slide.
`Esc` ends the presentation.

## Printing a page

Choose **Print…** in the page's **⋯** menu.
Your browser's print dialog opens, where you can print or choose "Save as PDF".

Only the page itself is printed: its title, tags and text, without Zonewiki's buttons, columns and links around it.
Folded sections print unfolded, and a page always prints light, even when your screen is dark.

## Light and dark

Zonewiki follows your device: when your system is set to dark mode, so is Zonewiki.
To choose yourself, open **Settings**, then the **Appearance** tab, and click **Light** or **Dark**; **Automatic** follows your device again.

You choose while signed in. The choice holds for the browser you make it in for a year, also after you sign out, so your phone and your computer can differ.
Printed pages are always light.

## Zonewiki on your home screen

On a phone you can add Zonewiki to the home screen, so it opens like an app, with its own icon.
In your phone's browser, open its menu and choose **Add to Home screen** (on an iPhone, the share button, then **Add to Home Screen**).

On Android, Zonewiki opens as an app of its own only when your wiki is reached over HTTPS;
over plain `http://` the icon just opens a browser tab.
