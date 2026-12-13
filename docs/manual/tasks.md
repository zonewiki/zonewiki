# Tasks

Zonewiki has a task app beside the wiki: what you have to do, when you plan to do it, and by when it must be done.
It is a task manager in its own right, with a board to plan your days, lists, repeating tasks and, in a team, assignees and comments, so you need no other one beside your wiki.
This page covers making and planning tasks, lists and who sees them, assigning tasks to others, and showing tasks on a wiki page.
Tasks share the wiki's links and search, so a task can point to a page and a page can show its tasks.

![The Tasks page on the Open tab, grouped by Plan: an Unplanned section, then Today, Tomorrow and the next days, each with its task cards](../screenshots/tasks.png)

## What a task is

A task has a **title** and, if you like, more:

| Part | What it is for |
|------|----------------|
| Description | Notes in Markdown, as on a page. `- [ ] item` lines are checkboxes: a task's subtasks, counted on its card ("☑ 1/3"). |
| Tags | One word each, such as `#work` or `#garden`. A tag sorts tasks across lists; it never moves a task. |
| List | The place the task is in, such as `shop` or `team`. A task is in exactly one list (see [Lists](#lists)). |
| Start date | The day you mean to work on it. From that day on it is on Today. |
| Due date | The deadline. Only a past due date makes a task overdue (red). |
| Importance | High (**!** before the title), Normal, or Low (**↓**, the title in grey). It marks a task; it never changes the order. |
| Assignee | With someone else to assign to (not only viewers): who does it (see [Assigning tasks](#assigning-tasks)). |

The two dates are independent: moving one never moves the other.
A start date in the past isn't a warning: the card says "since Sep 21", and the task is on Today until it's done.
If you plan a task to start after its deadline, Zonewiki asks **Move the deadline too?**, but never forbids it.

### Keep tasks

A **keep task** isn't archived when you tick it off: it goes back to Open, ready for next time.
That suits a shopping list: Open is the catalogue of staples, Today is what to buy now, and ticking an item off puts it back in the catalogue.
Its card shows ⟲ and when it was last done ("✓ Sep 21").
Turn it on with **+ Keep after done** in the task's dialog, and use **Won't do** to retire a staple for good.

### Repeating tasks

A task that comes back is a series.
In the task's dialog choose **+ Repeat**, then **Daily**, **Weekly**, **Monthly** or **Yearly**, and how often ("**Every** 2 weeks").
A repeating task needs a due or start date, which the series steps from.
Tick **From done** to count from the day you finish it instead of from the date.

When you complete a repeating task, the next one appears with its dates moved on, keeping the gap between start and deadline.
**Skip this occurrence** in the ⋯ menu drops one occurrence and brings the next one after today, so a missed daily task doesn't pile up.
Reopening the task you just completed removes the next one again, as long as you haven't changed it.
A keep task can't repeat: both say what happens after done.

## Making tasks

- **c t** on any page opens a new task in your **Inbox**, starting today; you stay on the page.
  On a phone, the **Task** button in the bottom bar does the same.
- **+ New** (or **n**) in a task list makes a task there: in that list, with its tags, and starting on the first day of the tab you are on (today on Today, none on Open).
  A task list of no one list on a page of the main space or of a space you write in starts a new task in that space's list **general** (made with the first task when the space has none), so that whoever reads the page sees it (one that shows tasks by person, `assignee=`, keeps it in your Inbox); choose **🔒 Inbox** in **List** to keep it yours.
  On your own pages and your private spaces' it starts in your Inbox.
- **Make a task** in the editor's formatting bar turns lines of a page into tasks and puts references to them in their place, handy for action items in meeting notes ([Make task](../spec/rendering.md#make-task)).
- Your assistant can make tasks too (see [AI assistants](assistants.md)).

The dialog says under the title where the task goes, and who will see it ("Adds to your Inbox: only you see it.", "Adds to the list Recipes / general: only the space Recipes sees it.").
A space's **general** that isn't there yet is said in the warning's colour.
A new task goes on top of the list, where you see it; drag it (or press **Ctrl+Shift+↓**) to where it belongs.
While you drag, its title goes along beside the pointer, and a line between the cards shows where it will land.

### Quick-add

At the end of a new task's title you can type shorthand, and the fields below follow as you type:

| Type | Sets | Example |
|------|------|---------|
| `today`, `tomorrow` or `tmrw` | the start date | `Call Ben tomorrow` |
| a weekday | the start date: the next one, never today | `Water plants fri` |
| `+3`, `+3d`, `+2w` | the start date, counted from today | `Renew passport +2w` |
| `2026-12-01` | the start date | |
| `due:` and any of the above | the due date | `Q3 plan due:fri` |
| `#word` | a tag, always: the list is chosen in the **List** field | `Milk #dairy` |
| `@name` or `@me` | the assignee (with someone else to assign to) | `Review draft @anna` |
| `!` or `!high`, `!low` | the importance, as a word of its own | `Pay rent !` |

Only words at the end count, and a word that would leave the title empty stays in it.
Changing a field by hand takes its word out of the title.

## The views

A task list has tabs, **Open** and **Today** at first, and a link to the closed tasks.

- **Open** is every open task.
- **Today** is what you're working on now: tasks that start today or earlier, are due today, or are overdue.
  It is worked top to bottom.
  With a work-in-progress limit set, it warns when it gets too full.
- **Closed (N) →** under the list shows the tasks you finished or closed as won't do, latest first, 50 at a time (**Show more**).
  A year switcher reaches older years.
  **← Back to Open** (or the tab you came from) returns.

Every tab but Open is a saved filter: Today is the filter `by:today`, and in **My tasks**, **All tasks** and a list you can save filters of your own as tabs ([Saving tabs](#saving-tabs)).
A tab follows its days: on Today a new task starts today, on a tab of the next two days it starts today too, and on a tab from next Monday on it starts on that Monday.
A tab of one day has no Plan board; empty, a tab says what it covers ("Nothing planned up to tomorrow").

Which tab a list opens on depends on what it is: your own tasks open on the first tab besides Open (Today, unless you changed it), a shared list or your Inbox on Open.
A link can open a tab by its name: `/tasks?mine=1&view=next_2_days` opens a tab you saved as **Next 2 days**.
**Tab** and **Shift+Tab** switch tabs.
When a list has more tabs than its line holds, the last ones go under **More ▾** at the end of the line.
Where the line gets short, **+ New** becomes **+**, and **Save as tab** and the **Order** menu become icons, so the filter field keeps room to type.

### Saving tabs

In **My tasks**, **All tasks** and a list (on its page or on a wiki page that shows it) the tabs are yours to arrange; a `[[tasks: mine=1]]` box on a page shows your My tasks tabs, and edits them there too:

- Type a filter, such as `#work by:+1`, and click **Save as tab** at the end of the filter field (or **Save as tab…** in the ⋯ menu), then give it a name.
  The tab keeps the filter, and the grouping and order you see.
- A click on the tab you are on (where it has a **▾**), or a right-click on any tab, has **Rename…**, **Edit…**, **Move left**, **Move right** and **Delete**.
  **Edit…** changes the name, the filter, how the tab shows its tasks, its order and its WIP limit.
- The first tab besides Open, wherever Open stands, can be renamed, edited and moved, but not deleted; **Open** can be renamed and moved.

My tasks' tabs are yours alone: in a `mine=1` box on a page, each reader sees their own, and its **Opens on** offers only Open and Today, which every reader has, and a tab the box already names in `view=`, as written.
All tasks' tabs are everyone's, set by the owners of the main space; anyone else can add tabs of their own after them, and **Edit…** on a tab of everyone's saves your own version of it, which takes its place for you.
A list's tabs work the same way: set by who manages the list, and anyone else who sees it adds tabs of their own.
**Use everyone's tabs** in the ⋯ menu takes your own tabs out again.
A list and a page that shows tasks have Open and Today, renamed in the list's settings ([Pins and list settings](#pins-and-list-settings)).
The rules are in [Saving and editing tabs](../spec/tasks.md#saving-and-editing-tabs).

### Ways to show a tab

The control next to the tabs (or **d**) picks how the tasks are grouped:

| Choice | Shows | Dragging a card onto a section |
|--------|-------|-------------------------------|
| **Flat** | One list in your order, a new task on top | puts it there in the order |
| **Plan** | A board by start date: Unplanned, Today, Tomorrow, the next days, Later (not on a tab of one day, such as Today) | sets its start date |
| **By person** | A section per assignee: Unassigned, You, then everyone else (with someone else in the wiki) | assigns it |
| **By list** | A section per list, the Inbox first (where a view holds several lists) | moves it to that list |

A list someone renamed or made while your page was open gets a section under its name, after the others; it takes a dragged card once you reload ([Sections by list](../spec/tasks.md#by-person-and-by-list)).

On every tab the **Order** menu (or **o**) sorts by **Manual**, **Due date** or **Created**; a tab saved with an order opens in it.
Only Manual can be reordered by dragging; the others are for reading.
While a tab is sorted the menu is marked in green, and the **×** beside it goes back to Manual.
A sort lasts while the browser tab is open; a new one starts in Manual again.
The manual order is one for everyone: where you drag a task in a list, it is for all who see the list.
Each space has its own order, of its tasks: a new task goes on top of its space, and a task moved to a list of another space goes on top there.
**All tasks** and other views of several spaces show them space by space, each in its order: the main space first, then your own tasks, then your spaces by title.
There you drag a task among its space's tasks; dropped on a task of another space, it stays where it was ([The manual order](../spec/tasks.md#the-manual-order)).
In **My tasks** the menu says **My order** instead: that order is yours alone ([My tasks](#my-tasks)).

### Planning your week

The Plan board is where you decide when to do things.
Drag a card from **Unplanned** onto a day to start it then, onto **Unplanned** to unplan it, or onto **Later** to pick a date a week or more away.
Within a day you can drag cards into order too.

Each day's header counts its tasks and how many are **due** that day, wherever their cards sit; click the count to see them.
Unplanned counts its overdue tasks, and Today its **carried** ones: tasks started on an earlier day and still open.
Click a header to fold a section, for example a long Unplanned backlog.

You don't need the mouse: select tasks and press **1**–**7** to start them on that day of the board (1 is today, 2 tomorrow), **0** to unplan, or **f** / **F** for today and tomorrow.
These work on every tab, on several selected tasks at once, and come with one undo.
The full rules are in [the Plan board](../spec/tasks.md#the-plan-board).

## Working with tasks

### Opening and editing

Click a task to select it; a long title then shows whole.
Click the chevron, 📝 or 💬 on its line (or press **→**) to show its description and latest comments under it.
Double-click a task, or press **Enter**, to open its dialog.
On a touch screen, tap once to select and tap again to open.

The dialog shows Title, Description, Tags, List, Due, Start and Importance.
Rarer fields are offered in a line underneath: **+ Repeat**, **+ Days before due** (another way to set the start date) and **+ Keep after done**.
The description has the editor's formatting bar and **Edit** | **Preview** (**F2**).
**Save** (or **Ctrl+Enter**) saves; if two people edit the same task, only the fields you changed are saved.
A save is whole or not at all: one Zonewiki couldn't write (a full disk, a file changed on the server meanwhile) changes nothing, also where it moves tasks between lists or spaces ([storage](../spec/tasks.md#storage)).
Where Zonewiki wrote it but couldn't finish, the notice says **Saved in part, not committed: check it** (open it to see what it holds now) or **Saved, but not committed to the history** (it is put there before Zonewiki stops, or by the next save of that list).
An assistant that made a new task this way is told so in the same words, followed by the task it made, so it checks that one rather than making it again.
A save that is refused, or gets no answer, brings the dialog back with what you typed; if you opened another task meanwhile, what you typed comes back the next time you open the first one (a new task's at the next **+ New**).
If you were signed out meanwhile, a notice says so: sign in in another tab, then **Save** again.

### Completing

Tick the checkbox to complete a task.
It is done at once, and stays where it was, ticked and struck through, so the list doesn't move while you tick the next one.
Untick it to take it back.
The ticked tasks leave together when you look at something else (another tab, grouping, sort or filter, or the page again) or ten minutes after your last tick; from then on they are under **Closed**.
If its description still has open checkboxes, Zonewiki asks first (**Complete anyway**).

A task you won't do is closed with **Won't do** (⋯ menu, the dialog, or the **Delete** key): it goes to Closed marked "✗ won't do" and can be reopened from there.
Tasks are closed, not deleted.
Who made a task (or an owner of its space) can remove a closed one with **Delete for good…** in its ⋯ menu, for a task made by mistake.

Most actions show a notice with **Undo**; **Ctrl+Z** does the same while it shows.
While a task file of the wiki can't be read, undoing a **Delete for good…** and saving a new task (its dialog picked the task's id when it opened) are refused ("please retry"), as an import is: whether the id is already a task's can't be told.

### Quick actions

The **⋯** on every card (or a right-click) has, in groups: **Edit…**; the task's time, which is **Start** with **Today**, **Tomorrow**, **Pick…** and **Unplan** beside it, **Due date…** and **Skip this occurrence** (repeating tasks); **Importance…**, **Move to list…**, **Assign…** (with someone else to assign to) and **Follow** (with someone else in the wiki); **Won't do**; and **Copy link**.
With a keyboard, a row shows the key that does the same at its right.
The ⏰ and 📅 on a card open a date picker with shortcuts: **Today**, **Tmrw**, **+2d**, **Mon**, **+1w**.
**Copy link** gives a link that opens the list with that task selected, to paste into chat, mail or a page.

### Selecting several tasks

**Shift+click** selects a range, **Ctrl+click** (Cmd on a Mac) adds one, and **Ctrl+A** takes every task shown.
On a phone, long-press a card and tap the others.
A bar at the bottom then acts on all of them: **All**, **Tag…**, **List…**, **Assign…**, **Today**, **Unplan**, **Done** and **Won't do**.
**Tag…** (or **t**, and **T** to remove) shows each tag the tasks carry with a three-way box: on all, on some, or removed.

### Filtering a list

Type in the filter field (**/**; on a phone, tap the funnel first) to narrow the list:

| Word | Shows the tasks |
|------|-----------------|
| any text | with it in the title or description |
| `#work`, `#a\|b`, `-#work` | with the tag, with either tag, without it |
| `list:shop`, `-list:shop`, `list:inbox` | in that list, not in it, in your Inbox; a list of a space is `list:recipes/todo`, one of your own `list:private/todo` |
| `!high`, `!low` | of that importance |
| `@anna`, `@me`, `@none` | assigned to Anna, to you, to no one |
| `from:me` | that you made |
| `is:updated`, `is:following` | with news for you, that you follow |
| `by:fri` | for today by Friday: starting or due by then, the ones carried over or overdue too |
| `due:today`, `due:<today`, `start:>=+3`, `due:none` | due today, due before today, starting in three days or later, without a due date |

A date word takes a day as a new task's title does: `today`, `tomorrow`, a weekday, `+3`, `+2w` or `2026-10-03`, counted from the day you look, so a saved filter keeps meaning the same days ahead.
To plan tomorrow, filter the **Open** tab with `by:tomorrow`: everything that will be on Today tomorrow, as one list (`/tasks?mine=1&view=open&group=none&search=by:tomorrow`); **Save as tab** keeps it as a tab.
An assistant knows the date words too: ask it for your tasks up to tomorrow, or those due before Friday.

A new task made while filtering gets the filter's tags, and on a saved tab the tab's tags too.
The full syntax is in [Filtering](../spec/tasks.md#filtering); to search tasks and pages together, see [Search](search.md).

## Lists

A **list** is a place a task is in: `shop`, `team`, `garden`.
A tag sorts tasks; a list holds them.
A task is in one list and can have any number of tags.

The Tasks page has a row of pills at the top: **My tasks**, **Updates** (it opens the Updates page: [News about your tasks](#news-about-your-tasks)), **Inbox**, your pinned lists, and **More ▾** with every other list and **All tasks**.
The first ones, each with a small icon, are views that are always there; after the thin line come your lists.
Each pill counts what is due today or overdue there.
When the pills don't fit on the line, swipe or scroll the row sideways; a faded end shows there are more that way.
On a wider screen (from about 1024 pixels) the lists are a column on the left instead, every list a line, with your pinned lists under **Pinned** ([The list switcher](../spec/tasks.md#the-list-switcher)).
The pill you pick is remembered: go to the wiki and click Tasks again, and you are back on it.
A task's card names its list wherever tasks of several lists show (My tasks, a list on a page); click the name to open that list.
Every list but the main space's is said with its space, by the space's title: **Recipes / todo**, and your own **Private / todo**, on a card, in the **List** field, in **Move to list…** and in the row of pills, so two lists of one name never look alike.
On a phone, tap the task first, then the name.

### Making a list

Choose **New list…** in the ⋯ menu beside the Tasks page's heading, give it a name, and it opens, pinned as a pill.
You can also make one from a task's **List** field or from **Move to list…**.
A name is one lowercase word; spaces become `-`.
It has to be new only in its space: the main space, each space and your own lists can each have a `todo`.

Put a task in a list with the **List** field of its dialog, **Move to list…**, or **m** on selected tasks.
Moving a task out of your Inbox into a list is called filing it.

### Who sees a list

A list is in a place, as a page is, and **For** in **New list…** chooses it, of the spaces you write in.
It starts on the space you are looking at: the space of the list the Tasks page shows, the space of the page you made it from; otherwise the main space. For a private task (in its List field, or moving private tasks) it starts on **Only you**, or on its private space for a task in one of that space's lists: nothing is shared unless you choose a space.
**New list…** in a task's **List** field and in **Move to list…** asks the same.
Closed with **Cancel** or Esc while the list is being made, it is made all the same, but no task is put in it; a notice says so.

| For | Who sees it and its tasks |
|-----|---------------------------|
| **The main space: its members see it** (or its title) | the main space's members, everyone unless it was narrowed |
| **dev: its members see it** (one of your spaces, by its title, 👥) | the space's members; the list is kept in the space's folder |
| **Only you** (🔒) | you alone |
| **🔒 Journal: only you** (one of your private spaces, by its title) | you alone; the list is kept in the space's folder, and its pill reads **Journal / todo** with the lock |

Whoever sees a list sees and changes its tasks.
A task is as private as its list: moving a private task to a shared list asks first, because it can't be made private again.
**Make shared…** in a private list's ⋯ menu shares the list with its tasks, with everyone or one of your spaces; there is no way back.
**Who sees it…** moves a shared list to everyone or to one of your spaces, its tasks with it.
Moving a task or a list to another space asks first, saying who will see it and who no longer will (those who only read there count as seeing it), and whose tasks will count as no one's because they only read there: for a task **Yes, move it** moves it; a list's dialog comes back with the question, and **Save** again moves it.
Anyone who writes in both spaces moves a task, a list's owners and its space's owners the list.
A task or a list that moves is gone from the space it left, which can't take it back: the move shows in Changes, and the task goes on where it went.
The full rules are in [Private lists](../spec/tasks.md#private-lists), [Moving a task or a list to another space](../spec/tasks.md#moving-a-task-or-a-list-to-another-space) and [Teams](teams.md).

A list is named with its space by a slash, in a link, on a page and in the filter: `recipes/todo` is the list `todo` of the space recipes, `private/todo` your own, `private/journal/todo` that of your private space journal, `main/todo` the main space's.
A plain `todo` is the list of the space the page is in (on a page of your private space journal, journal's), and on the Tasks page the main space's ([A list's address](../spec/tasks.md#a-lists-address)).

### The Inbox

The **Inbox** is the list everyone has without making it: a new task goes there unless it is made in a list, names one, or is made in a task list on a page of a space you write in (that space's **general**).
Your Inbox is yours alone, with one user in the wiki too, so what you capture stays private until you file it.
It can't be renamed, deleted or shared.

### My tasks

**My tasks** is your home view, where the Tasks link in the top bar goes and what its badge counts.
It holds what is yours to do: the tasks in your own lists (your Inbox, your private lists) and the shared tasks assigned to you.
An unassigned task in a shared list belongs to that list's backlog, not to everyone's My tasks; the list's heading shows "N unassigned", a link to all of them on the list's **Open** tab.
What you rank in My tasks is your own order, **My order** in the **Order** menu, and changes nothing in the lists.
A task that is new to you (one just given to you, one you just made) is on top there until you drag it into place.
An assistant asked to "put this first for me" ranks in the same order ([details](../spec/tasks.md#my-tasks)).
"Given to others: N" links to the tasks you made that someone else has.

### Pins and list settings

A pin only makes a list a pill: **Pin** and **Unpin** are in the list's ⋯ menu, and you drag pills to reorder them.
Pins are your own: a list you make is pinned for you, and a list someone else made is under **More** (your lists first) until you pin it.

**List settings…**, first in the ⋯ menu, sets how a list behaves for everyone who looks at it:

| Setting | What it does |
|---------|--------------|
| Opens on | The Open tab or any of the tabs everyone has here (by their names; your own only in My tasks) |
| The Open tab shows | Flat, Plan, By person or By list |
| WIP limit | Today warns at this many tasks; Plan's days turn amber (in My tasks, All tasks and a list whose tabs were changed each tab has its own: **Edit…** on the tab) |
| Tab names | Your own words for the list's tabs, such as Catalogue and Shopping (in My tasks, All tasks and a list whose tabs were changed you rename the tabs themselves: [Saving tabs](#saving-tabs)) |
| Tags of a new task | The tags a new task in this list gets |
| Keep tasks | New tasks here are keep tasks |
| Hide when sharing | Leaves the list out while sharing your screen |
| Leave out of My tasks | Your list's tasks stay out of My tasks and its count (a someday list) |

Only the first two show at first; the others are offered as "+ WIP limit" and so on.
On a wiki page that shows the list, **Opens on**, **The Open tab shows** and the filters are that page's own, written into its `[[tasks: …]]`; the rest is the list's wherever it shows.
The same menu has **Rename…**, **Who sees it…** and **Delete…**, for the list's owners (who made it) and the owners of its space (in the main space at first the admins).
A renamed list, or one moved to another space, is followed by the pages, tasks and pins that name it, wherever everyone who reads them sees the list where it is now; a page that people outside the list's space read keeps the old name, which then names no list.
Deleting a list keeps its tasks: the dialog asks which list they go to, or offers to close the open ones as won't do.

## Assigning tasks

A task in a shared list can be assigned to one person: who does it.
While you are alone in the wiki there is no one to give it to, and the ways to assign stay hidden (see [Top actions](navigation.md#top-actions)) until someone else who can be given tasks is in it: not a viewer, a disabled user or a sign-up still waiting for an admin.
Assigning never changes who sees or may change the task.

- In the dialog, type in **Assignee** (`@` lists everyone); in a new task's title, end with `@name`.
- On selected tasks, **Assign…** (or **a**) assigns them all at once, or to **No one**.
- On the board **By person**, drag a card onto someone's section.

When you share one of your own tasks, Zonewiki assigns it to you, so it stays in your My tasks.

### Giving away a task of your own

A private task (in your Inbox or a private list) is yours: **Assignee** shows your name, and it can't be no one's.
To give it to someone else, name them as you would on any task: in **Assignee**, with **Assign…**, or by dragging the card onto their section.
Zonewiki then asks which shared list the task goes to: in the dialog the **List** field is marked and offers the shared lists that person sees; after **Assign…** or a drag a list of them opens.
Choose one, and the task is shared there and theirs.
Everyone who sees that list sees the task from then on, and it can't be made private again; **Cancel** leaves it yours.
A task whose assignee has left (or lost access to the list, or only reads its space now) shows the name struck through and counts as no one's.
Nor is its news theirs: until they write in its space again, they hear of it only when someone mentions them, and the same goes for a task they follow there.
The full rules are in [Assigning tasks](../spec/users.md#assigning-tasks).

### News about your tasks

You are told what happens on a task you are assigned, made, or follow: someone gave it to you, commented, mentioned you, closed or reopened it, changed its due date or its description, or gave it to someone else.
If someone else changes the start date of a task you are assigned, that is news to you (it moves the task in or out of your **Today**); to its maker and followers it is not.
Tags, the title or the order changed are not news.

- **On the card** a mark says what happened: **new**, **anna commented**, **ben closed it**, **ben moved the date**, in every list.
  Opening the task takes the mark away.
- **Updates**, the page behind the **bell** at the top right ([Updates](navigation.md#updates)), holds every task with news, the latest first, also the ones that aren't yours to do.
  The bell's number is how many things are new; **Updates** in the row of lists leads to the same page.
  Each card there says everything that happened since you last looked, "ben commented twice · anna closed it", and shows the latest comment under it, so you can read most news without opening the task.
- **Reading one**: open the task, or click **Mark read** on its card in Updates; **Mark all read** beside the heading clears them all.
  A task you have read stays in Updates, dimmed, until you leave the page: **Mark unread** on its card makes it news again, and **Undo** beside the heading takes **Mark all read** back.
- **Follow** in a shared task's ⋯ menu or dialog tells you its news without making it yours to do.
- **Follow list** in a shared list's ⋯ menu (beside its heading) tells you the news of every task in it, and of each task someone adds to it, from then on.
  Nobody follows a list until they choose to.
  **Unfollow** on one of its tasks stops that task's news alone; **Unfollow list** stops the rest.
- **Mentions**: `@name` in a comment or description tells that person, even on a task they have nothing else to do with.
- **Mail**: Zonewiki mails you about your tasks if you ask it to: a task given to you, a mention, a comment on a task you have, gave or follow.
  You choose in **Settings**, **Notifications** ([Notifications](teams.md#notifications)); none is on until you tick it.
- **A mail every morning**: the box under **Each morning** on the same page sends one mail a morning with the updates on your tasks and the changes to [the pages you watch](history.md#watching-pages) since the last mail, and what is due today and overdue.
  A morning with nothing new and nothing due today sends no mail.
  The mail marks nothing as read: the news stays in the app until you look.
  If you want one mail a day and no more, tick this box and untick the other three.

## Comments and history

A task's dialog ends with **Comments**: click **Write a comment…** (or **Alt+C**), write, and press **Ctrl+Enter** or **Add**.
A comment is saved at once, not with the task, and keeps its line breaks.
If it can't be saved (Zonewiki refused it, gave no answer, or you were signed out meanwhile), a notice says so and the comment stays in its field, so you can try again.
It can use Markdown, links and files.
You can edit (✎) or delete (×) your own comments; the owners of a space can delete anyone's there.
A card shows 💬 with the number of comments; its details show the latest three.

**History**, a folded section in the dialog, lists what happened to the task and who did it: created, start and due dates changed, done, reopened, won't do, skipped, assigned, mentioned, shared.
Title and tag edits aren't listed; the wiki's git history keeps everything (see [History and undo](history.md)).
A repeating task's history runs across the series; each occurrence keeps its own comments, and **The occurrence before →** leads to the previous one.

## A task's files

Paste, drop or attach a file in a task's description or a comment, and it is uploaded with the task.
**Save** (or **Add** for a comment) pressed while a file still uploads waits for it, the dialog open, and saves the text with the file's link.
Pressed again while it waits, it saves at once without the file, and a notice says so.
Closed while a file still uploads (**Cancel**), the dialog doesn't get its link, also when you open the task again: a notice says the file wasn't attached.
The file belongs to the task: whoever sees the task sees the file, and nobody else.
A file pasted in a new task's dialog is yours alone until you save the task, and a task deleted for good takes its files with it out of everyone's sight (**Undo** brings them back).
The file is kept in the task's space and goes with the task when it moves to another list, in its space or another one: its link in the task stays the same.
If the other space already has a file of the same name, that one is kept as it is, and the task's file follows the next time Zonewiki starts, under a free name beside it.
Its earlier versions stay with the space the task left, for that space's people.

## Tasks on a page

### Showing a task list

Put `[[tasks:]]` on a line of its own, and the page shows a full task list there.
Parameters after the colon choose what it shows:

| Parameter | Example | Shows |
|-----------|---------|-------|
| `list` | `list=shop` | That list, with its settings; new tasks go into it. A plain name is a list of the page's space; another space's is `list=recipes/todo`, the main space's from a space's page `list=main/shop`. `list=inbox` shows each reader their Inbox. |
| `mine` | `mine=1` | My tasks, for whoever looks, with their own tabs |
| `tag` | `tag=work,-urgent` | Tasks with these tags, in any list: `,` both, `\|` either, `-` without |
| `assignee` | `assignee=me` | Tasks of that person; `me` is whoever looks, `none` no one |
| `view` | `view=today` | Opens on `today`, `open`, `closed` or a tab by its name (`view=next_2_days`); a name no tab has opens as without `view=` |
| `group` | `group=person` | How Open shows its tasks: `none`, `day`, `person`, `list` |

The rest comes with what the list shows: a list's WIP limit, tab names, keep tasks and the tags of a new task are set in the list's **List settings…** and hold on every page that shows it; a task list of no one list takes the tags of a new task from All tasks, and it and one of My tasks show Open and Today, not the tabs saved there.

For example:

```markdown
[[tasks: list=shop view=open]]
[[tasks: tag=garden group=none]]
[[tasks: list=team view=today group=person]]
[[tasks: assignee=me]]
```

You don't have to type it: the editor's **Task list** button writes it for you ([the task list dialog](../spec/editor.md#task-list-dialog)), and **List settings…** in the embed's ⋯ menu changes it.
A page that shows a list is listed on the list's page as a backlink; removing the embed or the page doesn't touch the list.
All parameters are in [Task list embed](../spec/tasks.md#task-list-embed).

### Pointing to one task

`[[task:…]]` shows a single task inline as a chip with its checkbox, title, dates and list; you can tick it right on the page.
Type `[[task:` in the editor and pick the task by its title: Zonewiki fills in its id.
A repeating task's chip always shows the current occurrence.

The other way round, a `[[wikilink]]` in a task's title or description lists the task under the page's **Linked tasks**.
**Discuss…** in a page's menu makes such a task from the page, to raise a point on it (see [Discussing a page](pages.md#discussing-a-page)).

## Renaming a tag

Open the tag's view, such as `/tasks?tag=garden`, and choose **Rename tag…** in the ⋯ menu.
Zonewiki renames it on every task and in the pages' `tag=` embeds and links of the spaces you write in, in one change you can undo; a space you aren't in keeps the old tag.
Renaming to a tag that already exists merges the two, after asking.

## Export and import

**Export tasks** in a list's ⋯ menu downloads its tasks as a JSON file, open and closed, with descriptions, comments and history; it is there for everyone who sees the list, a viewer too.
**Import tasks…** reads such a file into the list you are in, if you may add tasks to it; you can give the imported tasks a tag of your own, to find them again.
A task already in the wiki is skipped, so importing twice adds nothing, and the notice has **Undo**.
While a task file of the wiki can't be read, the import is refused ("please retry"): which tasks are already here can't be told.
A plain JSON list such as `[{"title": "Buy seeds"}]` works too.
See [Export and import](../spec/tasks.md#export-and-import) and [Your data](your-data.md).

## Keyboard and touch

The main keys in a task list (**?** shows them all):

| Keys | What they do |
|------|--------------|
| **c t**, **n** | New task in your Inbox; new task in this list |
| **j** / **k** or **↓** / **↑** | Next / previous task (with **Shift**, select along the way) |
| **Enter**, **Space**, **Delete** | Open, complete, won't do |
| **→** / **←** | Show / hide the description and comments |
| **f**, **F**, **1**–**7**, **0** | Start today, tomorrow, on that day of the board; unplan |
| **i**, **t** / **T**, **m**, **a** | Importance; add / remove tags; move to a list; assign |
| **Ctrl+Shift+↑** / **↓** | Move in the manual order |
| **d**, **o**, **Tab** | Grouping; order; next tab |
| **/**, **#**, **@** | Filter; filter by tag; filter by person |
| **Ctrl+Z** | Undo the last action, while its notice shows |

On a touch screen:

| Gesture | What it does |
|---------|--------------|
| Tap, tap again | Select (and show a long title); open the dialog |
| Swipe right | Start today |
| Swipe left | Unplan (clear the start date) |
| Long-press and drag | Move the card, onto a day, a section or a place in the order |
| Long-press and let go | Select several |

The full lists are in [Keyboard shortcuts](../spec/tasks.md#keyboard-shortcuts) and [Touch](../spec/tasks.md#touch); see also [Getting around](navigation.md).
