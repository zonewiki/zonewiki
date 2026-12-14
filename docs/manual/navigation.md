# Getting around

How to move around Zonewiki: the modules, a folder's list of pages, the buttons at the top of each page, the tab bar on a phone, and the keyboard shortcuts.
It also covers showing your screen to others (Sharing mode), presenting a page as slides, printing, dark mode and installing Zonewiki on a phone's home screen.

## The module switcher

At the top left of every page are the modules, as pills: **Wiki** (or your wiki's title), **Tasks** and **Notes**.
Click one to go there; the one you're in is shaded.
The green Z in front of **Wiki** takes you to the home page.

Signed in, the switcher has two pills:
the pages, **Wiki · Private**, and your tools, **Tasks · Notes**.
**Private** and **Notes** carry a small lock: only you see what's in them.
Once you have a private space besides your private pages, **Private** (on a phone its tab too) opens a menu: **🔒 Private**, your private home, first, then your private spaces by their titles, with **Find a space…** when there are more than ten; in sharing mode it goes to your private home without the menu.
If you're in a space, its pill stands between Wiki and Private:

- in one space, the pill carries the space's title and goes to its home page;
- in several, it says **Spaces** and opens a menu of your spaces' homes, by their titles (and names, where a title differs from its space's name), with **All your spaces** at the end; the spaces you opened last in this browser come first, the latest at the top, and the others follow by name;
- in more than ten, the menu opens on **Find a space…**: type part of a space's title or name, then **Enter** opens the first one left, or ↓ and ↑ pick one.

[Teams](teams.md) explains private pages and spaces.

### Pages that link here

When other pages link to the one you're on, a `← 3` chip at the end of the row says how many.
Point at it (tap it on a phone) to see which pages they are.
On a wide screen they're listed in the right-hand column instead, under **Backlinks**.

## A folder's pages

Above each page, the breadcrumb names the folders it is in, such as **The main space › Recipes › Cakes › Sponge** (your wiki's title in place of **The main space**, where it has one; a private page or a space's starts with **🔒 Private** or the space).
Click a folder there to see what it holds, or the first crumb for the folders and pages at the top: its folders first, each with how many pages are in it, then its pages with their title, the line that says what each is about, and the day it was last changed.
A folder's `index` page comes first.
When the row is too narrow for every name, the folders in the middle make way for a **…**; the nearest folder and the page stay.

- **Sort by name · last edit** above the list switches the order.
- **New page here** opens the form for a new page's name, made in that folder.
  It is there only where you can write.
- **Move folder…** moves the folder's pages, and the folders in it, to a folder in a space you write in: choose the space and the folder's name there. Not in sharing mode.
  A move to other people says first who will see the pages and who no longer will, and asks **Yes, move it** ([Moving a page to more or fewer readers](teams.md#moving-a-page-to-more-or-fewer-readers)).
- In a space, the first crumb (**👥 dev**; **🔒 Private** for your own pages, **🔒 Journal** in a private space of yours) shows the space's top folder.
  The main space's top is at `/folder/`.

You see only the folders that hold a page you can see, and only those pages are counted.
The full rules are in [the spec](../spec/navigation.md#the-folder-view).

## Top actions

At the top right of each page, on a computer:

| Button | Does |
|--------|------|
| **Sharing** | Only while [Sharing mode](#sharing-mode) is on: turns it off |
| **Search** | Opens the search, as `Ctrl+P` does (see [Search](search.md)) |
| The bell | **Updates**, with how many things are new (see [Updates](#updates)) |
| Your initial | The user menu, with **Changes** and **Watched pages**, **Settings**, **Admin** (for admins), **Help** and **Sign out** |

On a phone the bell and your initial are at the top right, on the same line as the breadcrumb: tap your initial for the user menu.
Search is in the tab bar there.

There are no "new" buttons here: a new note is `c n` and a new task `c t`.

While you are the only one in the wiki, Zonewiki leaves out what is for working with others: **Follow**, a task's **Tell…**, **Discuss…**, the **By person** view, the **Unassigned** line, the **By** filter of Changes, and the `@` key in Tasks.
They come back once someone else is in the wiki, a viewer too, on the next page you open; a sign-up still waiting for an admin, or a disabled user, doesn't count.
**Assign…**, a task's **Assignee** field and the `a` key need someone you can give a task to: a viewer beside you isn't one.
An admin alone keeps **Invite people** on the empty home page, the way to change that.
A new page comes from a link to it (see [Pages](pages.md)).

Next to these buttons, a count of uncommitted changes may appear: pages changed outside Zonewiki, or not saved as a version yet.
[History and undo](history.md) explains what to do with them.

## The tab bar on a phone

On a phone, the modules and actions are in a tab bar at the bottom of the screen:

| Tabs | Do |
|------|----|
| **Wiki**, **Tasks**, **Notes** (signed in also **Private**, and a space's pill if you're in one) | Go to that module |
| **Note** | Write a new note |
| **Task** | Add a new task; in Tasks, a new task in the list you're looking at |
| **Search** | Open the search |

The bar hides while you type, since the keyboard needs the room.

![Zonewiki on a phone: a wiki page and the Today tab of Tasks, each with the tab bar at the bottom](../screenshots/phone.png)

## The Tasks counts

The **Tasks** pill (and the Tasks tab on a phone) shows how your tasks stand, so you see it from any page:
its number is how many tasks are due today or overdue.
Point at the pill to read the details, such as "Tasks: 5 for today · 1 overdue · 1 due today".
Nothing shows when there's nothing to say.

The Tasks pill goes to **My tasks**: your own tasks, and the shared ones assigned to you.
Once you open another list on the Tasks page, the pill brings you back to that list instead, until you close the browser.
The counts are of My tasks all the same, and they update every minute while you use the page.
See [Tasks](tasks.md).

## Updates

The **bell** at the top right, beside the search, says how many things are new for you, on every page.
Click it, or press `g` then `u`, to open **Updates**, the page that lists them.
It shows only the kinds of news there are, each heading with how many are unread:

- **Mentions on pages**: the pages where someone wrote your name ([Mentioning someone](writing.md#mentioning-someone)), each with the line that names you, and the pages someone wants you to see ([Telling someone about a page](writing.md#telling-someone-about-a-page)), with the line they wrote. Click a row to go to the place.
- **Pages you watch**: the pages you watch that others changed ([Watching pages](history.md#watching-pages)), each with who changed it and how often. **What changed** shows everything since you last looked, in one view.
- **Tasks**: every task with news, such as one given to you, a comment or a mention ([News about your tasks](tasks.md#news-about-your-tasks)).

Opening something marks it read.
**Mark read** at the right of a row or card reads it without opening it; it stays where it was, dimmed, until you leave the page, and **Mark unread** makes it news again.
**Mark all read** beside the heading clears everything, and then says **Undo**, which brings it all back.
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
| `S` (Shift+s) | Sharing mode on and off |
| `g` then `h` | Go to the home page |
| `g` then `n` | Go to Notes |
| `g` then `t` | Go to Tasks (My tasks, or the list you were on last) |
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
| `F2` | Preview on and off |
| `Ctrl+B` / `Ctrl+I` | Bold / italic |
| `Ctrl+K` | Link |
| `Ctrl+Shift+X` | Tick or untick a checkbox |
| `Enter` | Follow the `[[link]]` at the cursor; turn a selection into a `[[link]]`; in a list, start the next item |
| `Tab` | Indent, or expand a snippet |
| `/date`, `/time`, `/datetime`, then `Tab` | Insert today's date, the time, or both |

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
| `j` `k` or `↓` `↑` | Next / previous task |
| `Shift+j` `Shift+k` or `Shift+↓` `Shift+↑` | Select more along the way |
| `Shift+click` / `Ctrl+click` | Select a range / one more |
| `Ctrl+A` | Select every task shown |
| `l` `h` or `→` `←` | Open / close the details |
| `Esc` | Close the details, then deselect |
| `n` | New task in this list |
| `Enter` | Edit |
| `Space` | Complete or reopen |
| `Delete` | Close as won't do |
| `Ctrl+Shift+↑` `↓` or `Ctrl+Shift+J` `K` | Move up / down |
| `Shift+F10` or `Menu` | The task's ⋯ menu |
| `Ctrl+Z` | Undo, while Zonewiki offers it |
| `Tab` / `Shift+Tab` | Next / previous tab |
| `o` | Order: manual, by due date, newest |
| `d` | Show as a list, a plan, by person or by list |
| `/` | Filter |
| `#` | Filter by a tag |
| `@` | Filter by a person (with someone else in the wiki) |
| `f` / `F` | Start today / tomorrow |
| `1` to `7` | Start on that day (`1` is today) |
| `0` | Unplan |
| `i` | Importance: high, low, normal |
| `t` / `T` | Add / remove tags |
| `m` | Move to a list |
| `a` | Assign (with someone else to assign to) |

The keys from `n` on act on the selected tasks.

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
The page you're on stays as it is, but what would show *other* pages around it is hidden:

- Backlinks, Linked tasks, Related, Links to and Files;
- the Tasks counts and the uncommitted count;
- the search dialog's lists of recently visited and recently edited pages (it lists nothing until you type);
- the names of your spaces: the Spaces button says only Spaces and opens the list of your spaces, without its menu; search's Where offers no space, and the ⋯ menu has no **Share…**.

Turn it on with `S` (Shift+s).
While it's on, a thin amber bar runs across the top of the screen and an amber **Sharing** button sits at the top right: click it, or press `S` again, to turn it off.
It stays on, also after a reload, until you turn it off.
Phones have no switch for it.

### Pages not for sharing

Some pages are hidden entirely in Sharing mode: by default, pages tagged `#noshare`.
They're left out of search, Notes and every list, a link to one shows as plain text, and opening one shows only "Hidden page".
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
There's no switch in Zonewiki itself; change it in your system's or browser's settings.

## Zonewiki on your home screen

On a phone you can add Zonewiki to the home screen, so it opens like an app, with its own icon.
In your phone's browser, open its menu and choose **Add to Home screen** (on an iPhone, the share button, then **Add to Home Screen**).

On Android, Zonewiki opens as an app of its own only when your wiki is reached over HTTPS;
over plain `http://` the icon just opens a browser tab.
