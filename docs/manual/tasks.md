# Tasks

Zonewiki has a task app beside the wiki: what you have to do, when you plan to do it, and by when it must be done.
It is a full task manager, with a board to plan your days, lists, repeating tasks and, in a team, assignees and comments.
Tasks share the wiki's links and search, so a task can point to a page and a page can show its tasks.

![The Tasks page on the Open tab, grouped by Plan: an Unplanned section, then Today, Tomorrow and the next days, each with its tasks, and the chosen one's details beside them](../screenshots/tasks.png)

## What a task is

A task has a **title** and, if you like, more:

| Part | What it is for |
|------|----------------|
| Description | Notes in Markdown, as on a page. `- [ ] item` lines are checkboxes: a task's subtasks, counted on its card ("1/3" beside a ticked box). |
| Tags | One word each, such as `#work` or `#garden`. A tag sorts tasks across lists; it never moves a task. |
| List | The place the task is in, such as `shop` or `team`. A task is in exactly one list (see [Lists](#lists)). |
| Start date | The day you mean to work on it. From that day on it is on Today. |
| Due date | The deadline. Only a past due date makes a task overdue (red). |
| Importance | High (**!** before the title), Normal, or Low (**↓**, the title in grey). It marks a task; it never changes the order. |
| Assignee | Who does it, once someone else uses the wiki (see [Assigning tasks](#assigning-tasks)). |

The two dates are independent: moving one never moves the other.
A start date in the past isn't a warning: the card says "since Sep 21" (on **Plan** when you point at it), and the task is on Today until it's done.
If you plan a task to start after its deadline, Zonewiki asks **Move the deadline too?**, but never forbids it.

### Keep tasks

A **keep task** isn't archived when you tick it off: it goes back to Open, ready for next time.
That suits a shopping list: Open is the catalogue of staples, Today is what to buy now (add a **Today** tab to the list with **Add a tab…** in a tab's menu), and ticking an item off puts it back in the catalogue.
Its card shows an arrow turning back and, after a check mark, when it was last done ("Sep 21").
Turn it on with **+ Keep after done** in the task's details, and use **Won't do** to retire a staple for good.

### Repeating tasks

A task that comes back is a series.
In the task's details choose **+ Repeat**, then **Daily**, **Weekly**, **Monthly** or **Yearly**, and how often ("**Every** 2 weeks").
A repeating task needs a due or start date, which the series steps from.
Tick **From done** to count from the day you finish it instead of from the date.

When you complete a repeating task, the next one appears with its dates moved on, keeping the gap between start and deadline.
**Skip this occurrence** in the ⋯ menu drops one occurrence and brings the next one after today, so a missed daily task doesn't pile up.
Reopening the task you just completed removes the next one again, as long as you haven't changed it.
If the next one is still there, open or done, completing the task again doesn't make another.
A keep task can't repeat: both say what happens after done.

## Making tasks

- `c` then `t` on any page opens a new task in your **Inbox**, starting today; you stay on the page.
  On a phone, the **Task** button in the bottom bar does the same.
- **New task** (or `n`) in a task list makes a task there, with the list's tags.
  It starts on the first day the tab covers: today on Today, none on Open, next Monday on a tab that starts next Monday.
- **Make a task** in the editor's formatting bar turns lines of a page into tasks and puts references to them in their place, handy for action items in meeting notes.
- Your assistant can make tasks too (see [AI assistants](assistants.md)).

Where **New task** puts the task:

| Where you click **New task** | The task goes to |
|------------------------------|------------------|
| A list, on its own or on a page | That list |
| **My tasks**, **All tasks**, or a task list filtered by person (`assignee=`) | Your **Inbox** |
| A task list that shows several lists, on a page of the main space or of a space you write in | That space's list **general**, so the page's readers see it (the list is made with its first task) |
| The same, on your own pages or a private space's pages | Your **Inbox** |

Under the title the dialog says where the task goes and who will see it ("Adds to your Inbox: only you see it.").
To put it elsewhere, change the **List** field before you save; **🔒 Inbox** keeps it to yourself.
A new task goes on top of the list; drag it (or press `Ctrl+Shift+↓`) to where it belongs.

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
| `@name` or `@me` | the assignee | `Review draft @anna` |
| `!` or `!high`, `!low` | the importance, as a word of its own | `Pay rent !` |

Only words at the end count, and a word that would leave the title empty stays in it.
Changing a field by hand takes its word out of the title.

## The views

A task list has tabs and a link to the closed tasks.
A new list starts with one tab, **Open**; your **My tasks**, there once the wiki has a list, starts with **Open** and **Today**.
**All tasks**, which a new wiki opens, has **Open** alone, with a **Today** section on its **Plan** board.

- **Open** is every open task.
- **Today** is what you're working on now: tasks that start today or earlier, are due today, or are overdue.
  It is worked top to bottom.
- A tab with a work-in-progress limit (WIP limit) warns when it gets too full.
- **Closed (N) →** under the list shows the tasks you finished or closed as won't do, latest first, 50 at a time (**Show more**).
  A year switcher reaches older years.
  **← Back to Open** (or the tab you came from) returns.

Every tab but Open is a saved filter: Today is the filter `by:today`, and you can add tabs of your own ([Saving tabs](#saving-tabs)).
Hover over a tab to see its filter (not in sharing mode).
Empty, a tab says what it covers ("Nothing planned up to tomorrow").
When some tasks can't be read just then, a line above the list says that some may be missing.

A list opens on the tab its **Opens on** setting names ([Pins and list settings](#pins-and-list-settings)), else on its leftmost tab.
**My tasks** opens on **Today** at first.
A link can open a tab by its name: `/tasks?list=mine&view=next_2_days` opens a tab you saved as **Next 2 days**.
The address of the Tasks page holds the tab you are on, its grouping and its order: a reload or a bookmark opens the same.
It has a code in place of a tab's name, so a link you copy doesn't show the name.
`Tab` and `Shift+Tab` switch tabs.
Tabs that don't fit beside the buttons go under **More ▾** at the end of the line, the last ones first.
On a phone the row of tabs scrolls sideways instead, and fades at the edge where it goes on.

### Saving tabs

Click the **▾** of the tab you are on, or right-click any tab, and choose **Add a tab…** to add one from a short menu:

| Pick | Adds a tab that shows |
|------|-----------------------|
| **Today** | what starts today or earlier, is due today, or is overdue |
| **Tomorrow** | the same up to tomorrow |
| **Next 7 days** | the same for the coming week |

So a Today tab you deleted is back with **▾** › **Add a tab…** › **Today**.
To save a filter of your own:

1. Click the funnel and type a filter, such as `#work by:+1`.
2. Click the disk at the end of the filter field (**Save as tab**).
3. Give it a name.

The tab keeps the filter, and the grouping and order you see.
The same menu of a tab has **Rename…**, **Edit…**, **Move left**, **Move right** and **Delete**.
**Edit…** changes the name, the filter, how the tab shows its tasks, its order and its WIP limit; on **Open**, the name and the WIP limit.
Any tab but **Open** can be deleted, Today too; **Open** can be renamed, moved and given a WIP limit.

Whose tabs they are:

- **My tasks** and your **Inbox**: the tabs are yours alone.
  A `[[tasks: list=mine]]` box on a page shows each reader their own My tasks tabs, and edits them there too.
- **All tasks**: the owners of the main space set everyone's tabs.
  Anyone else can add tabs of their own after them, and **Edit…** on one of everyone's tabs makes your own version of it.
- **A list**: the same, with the list's managers in place of the owners.
- **Use everyone's tabs** in the ⋯ menu takes your own tabs out again.

Where you may change everyone's tabs (on a list you manage, or on **All tasks** as an owner of the main space), a new tab asks who it is for: **Just me** (chosen at first) or **Everyone**.
**Just me** keeps the tab to yourself; **Everyone** adds it for everyone who sees the list, or **All tasks**.

The full rules: [Saving and editing tabs](../spec/tasks.md#saving-and-editing-tabs).

### Ways to show a tab

The control next to the tabs (or `d`) picks how the tasks are grouped:

| Choice | Shows | Dragging a card onto a section |
|--------|-------|-------------------------------|
| **Flat** | One list in your order, a new task on top | puts it there in the order |
| **Plan** | A board by start date: Unplanned, Today, Tomorrow, the next days, Later (not on a tab of one day, such as Today) | sets its start date |
| **By person** | A section per assignee: Unassigned, You, then everyone else | assigns it |
| **By list** | A section per list, the Inbox first (where a view holds several lists) | moves it to that list |

On every tab the **Order** menu (or `o`) sorts by **Manual**, **Due date** or **Created**; a tab saved with an order opens in it.
Only Manual can be reordered by dragging.
In the manual order the menu is only an icon; while a tab is sorted it is shaded and says by what, and its first entry, **Manual**, goes back.
A sort lasts while the page is open, and on the Tasks page through a reload too.

The manual order is shared: where you drag a task, it moves for everyone who sees it.
Views of several spaces, such as **All tasks**, show the tasks space by space, and you drag a task only among its own space's tasks.
In **My tasks** the menu says **My order** instead: that order is yours alone ([My tasks](#my-tasks)).
The full rules: [The manual order](../spec/tasks.md#the-manual-order).

### Planning your week

The Plan board is where you decide when to do things.
Drag a card from **Unplanned** onto a day to start it then, onto **Unplanned** to unplan it, or onto **Later** to pick a date a week or more away.
Within a day you can drag cards into order too.

Each day's header counts its tasks and how many are **due** that day, wherever their cards sit; click the count to see them.
Unplanned counts its overdue tasks, and Today its **carried** ones: tasks started on an earlier day and still open.
Click a header to fold a section, for example a long Unplanned backlog.

Without the mouse: select tasks and press `1`–`7` to start them on that day of the board (`1` is today), `0` to unplan, or `f` / `F` for today and tomorrow.
These work on every tab and on several tasks at once, with one undo.
The full rules: [The Plan board](../spec/tasks.md#the-plan-board).

## Working with tasks

### Opening and editing

Click a task to select it; a long title then shows whole.
Click the chevron, the lines of text or the speech bubble on its line (or press `→`) to show its description and latest comments under it.
Double-click a task, or press `Enter`, to edit it.
On a touch screen, tap once to select and tap again to open.

In a wide window the Tasks page shows the selected task's details beside the list: dates, description, comments and all.
**⋯** beside its title has the same menu as the task's line.
Change something there, and **Save** and **Discard** appear at the bottom.
Until you choose one, the details stay on that task; if you click another or press **New task**, Zonewiki asks: save, discard or stay.
`Esc` takes you back to the list without discarding anything, a comment you are writing included.
If the same field was changed elsewhere meanwhile, its new text shows above **Save**: **Take it** puts it in place of yours, **Keep mine** lets **Save** write yours over it.
In a narrower window a task opens in a dialog instead, and so does a new task everywhere.

A task has Title, Description, Tags, List, Due, Start and Importance.
Rarer fields are offered in a line underneath: **+ Repeat**, **+ Days before due** (another way to set the start date) and **+ Keep after done**.
The description has the editor's formatting bar and **Edit** | **Preview** (`F2`).
Where it is shown as the finished text, click into it to edit it there.
**Save** (or `Ctrl+Enter`) saves; if two people edit the same task, only the fields you changed are saved.
The dialog closes once the task is saved.
If a save fails, the form says why and what you typed is still there, so you can try again, or click **Cancel** to give a new task up.
If you were signed out meanwhile, it says so: sign in in another tab, then click **Save** again.
If someone else signed in in the same browser meanwhile, nothing you do in the old tab is saved as theirs.

### Completing

Tick the checkbox to complete a task.
It stays where it was, ticked and struck through, so the list doesn't move while you tick the next one; untick it to take it back.
The ticked tasks leave together when you look at something else, or ten minutes after your last tick; from then on they are under **Closed**.
If its description still has open checkboxes, Zonewiki asks first (**Complete anyway**).

A task you won't do is closed with **Won't do** (⋯ menu, the dialog, or the `Delete` key): it goes to Closed marked "✗ won't do" and can be reopened from there.
Tasks are closed, not deleted.
Who made a task (or an owner of its space) can remove a closed one with **Delete for good…** in its ⋯ menu, for a task made by mistake.

Most actions show a notice with **Undo**; `Ctrl+Z` does the same while it shows.
It takes back only what you just did: what someone else changed on the task in the meantime stays, and where that is the same thing (the due date you both moved), the notice says so.
If someone closed the task again in the meantime, undoing your own closing leaves theirs, and the notice says so.

### Quick actions

The **⋯** on every card (or a right-click) has:

- **Edit…**;
- the task's time: **Start** (**Today**, **Tomorrow**, **Pick…**, **Unplan**), **Due date…**, and **Skip this occurrence** for a repeating task;
- **Importance…**, **Move to list…**, **Assign…** and **Follow**;
- **Won't do** (**Reopen** on a closed task);
- **Tell…** on a shared task, to name someone in a comment;
- **Copy link**: a link that opens the list with that task selected, to paste into chat, mail or a page.

With a keyboard, each row shows its key at the right.
The clock (due) and the calendar (start) on a card open a date picker with shortcuts: **Today**, **Tmrw**, **+2d**, **Mon**, **+1w**.

### Selecting several tasks

`Shift+click` selects a range, `Ctrl+click` (`Cmd` on a Mac) adds one, and `Ctrl+A` takes every task shown.
On a phone, long-press a card and tap the others.
A bar at the bottom then acts on all of them: **All**, **Tag…**, **List…**, **Assign…**, **Today**, **Unplan**, **Done** and **Won't do**.
**Tag…** (or `t`, and `T` to remove) shows each tag the tasks carry with a three-way box: on all, on some, or removed.

### Filtering a list

Click the funnel above the list (or press `/`) and type to narrow the list.
The filter field closes when you click elsewhere, press `Esc` or click the funnel again, and the filter then stands above the list as text: click it to change it, or its **×** to clear it.
The funnel stays marked while a filter of yours is on.
On a wiki page, the name of the task list shown stands there too, in grey, and the tags or people it is limited to: the page sets them, so they have no **×**.
Clicking a tag on a task adds it to the filter; on a phone, tap the task first, then its tag.

These words filter:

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

A date word takes a day as a new task's title does (`today`, `tomorrow`, a weekday, `+3`, `+2w` or `2026-10-03`), counted from the day you look, so a saved filter keeps meaning the same days ahead.
To plan tomorrow, filter the **Open** tab with `by:tomorrow`: everything that will be on Today tomorrow, as one list; **Save as tab** keeps it as a tab.
An assistant knows the date words too: ask it for your tasks up to tomorrow, or those due before Friday.

A new task made while filtering gets the filter's tags, and on a saved tab the tab's tags too.
To search tasks and pages together, see [Search](search.md).
The full syntax: [Filtering](../spec/tasks.md#filtering).

## Lists

A **list** is a place a task is in: `shop`, `team`, `garden`.
A tag sorts tasks; a list holds them.
A task is in one list and can have any number of tags.

On a computer the lists stand in the sidebar, under **Lists**, on every page: **My tasks**, **Inbox**, **All tasks** and your pinned lists, or all of them while you haven't chosen any and they are few.
The last line under them, such as **⋯ 5 more**, opens the others, with a field to find one.
Where the sidebar is a strip of icons, click its **Tasks** icon: a menu has them all.
On a phone, the row of pills at the top of the Tasks page has **My tasks**, **Inbox**, your pinned lists, and **More ▾** with every other list and **All tasks**.
The number beside a list is what is due today or overdue there. What is new for you is behind the **bell** in the sidebar ([News about your tasks](#news-about-your-tasks)).
Zonewiki remembers the list you picked: the phone's **Tasks** tab, or `g` then `t`, leads back to it.

Where tasks of several lists show, a card names its list; click the name to open it (on a phone, tap the task first).
A list of a space is named with the space's title, such as **Recipes / todo**, and your own as **Private / todo** (or your title for that space), so two lists of one name never look alike.

### Making a list

Choose **New list…** in the ⋯ menu beside the Tasks page's heading, give it a name, and it opens, pinned.
You can also make one from a task's **List** field or from **Move to list…**.
A name is one lowercase word; spaces become `-`.
It has to be new only in its space: the main space, each space and your own lists can each have a `todo`.

Put a task in a list with the **List** field of its details, **Move to list…**, or `m` on selected tasks.
Moving a task out of your Inbox into a list is called filing it.

### Who sees a list

A list is in a place, as a page is.
**For** in **New list…** chooses the place, among the spaces you write in.
It starts on the space you are looking at; for a private task it starts on **Only you**, so nothing is shared unless you choose a space.

| For | Who sees it and its tasks |
|-----|---------------------------|
| **The main space: its members see it** (or its title) | the main space's members, everyone unless it was narrowed |
| **dev: its members see it** (one of your spaces, by its title) | the space's members; the list is kept in the space's folder |
| **Only you** | you alone |
| **🔒 Journal: only you** (one of your private spaces, by its title) | you alone; the list is kept in the space's folder, and it reads **Journal / todo** with a lock |

Whoever sees a list sees and changes its tasks.
A task is as private as its list: moving a private task to a shared list asks first, because it can't be made private again.
**Make shared…** in a private list's **List settings…** (in the ⋯ menu) shares the list and its tasks with everyone or one of your spaces; there is no way back.
**Change…** beside **Who sees it**, in the same place, moves a shared list, with its tasks, to everyone or to one of your spaces.

Moving a task or a list to another space asks first, saying who will see it and who will no longer see it.
Anyone who writes in both spaces can move a task; a list's owners and its space's owners can move the list.
The space it left can't take it back; the move shows in Changes.
The full rules: [Moving a task or a list to another space](../spec/tasks.md#moving-a-task-or-a-list-to-another-space).

In a link, on a page and in the filter, a list is named with its space and a slash: `recipes/todo` is the list `todo` of the space recipes, `private/todo` your own, `private/journal/todo` that of your private space journal, `main/todo` the main space's.
A plain `todo` is the list of the space the page is in, and on the Tasks page the main space's.

### The Inbox

The **Inbox** is the list everyone has without making it: a new task goes there unless you make it in a list or name one ([Making tasks](#making-tasks)).
Your Inbox is yours alone, so what you capture stays private until you file it.
Its tabs and its **Opens on** are yours too.
It can't be renamed, deleted or shared.

### My tasks

**My tasks** is your home view, where the Tasks link in the top bar goes and what its badge counts.
It comes with the first task list: until there is one, the link opens **All tasks**.
It holds what is yours to do: the tasks in your own lists (your Inbox, your private lists) and the shared tasks assigned to you.
An unassigned task in a shared list belongs to that list's backlog, not to everyone's My tasks; the list's heading shows "N unassigned", a link to all of them.
To have them in your My tasks all the same, choose **List settings…** in the list's ⋯ menu and tick **Show its unassigned tasks in My tasks**.
It is for you alone, list by list: you then see what no one has taken yet, and a task leaves your My tasks when someone else takes it.
Each says **Unassigned**, and they are below your own tasks until you drag them into place; one you take goes on top.
Untick it, and they are out again.
A viewer, who is given no tasks, has no My tasks: their Tasks link opens **All tasks**.
What you rank in My tasks is your own order, **My order** in the **Order** menu, and changes nothing in the lists.
A task that is new to you (one just given to you, one you just made) is on top there until you drag it into place.
"Given to others: N" links to the tasks you made that someone else has.

### Pins and list settings

A pin only gives a list a line in the sidebar, or on a phone a pill.
On a wide screen, click the **⋯** at the right of **Lists** in the sidebar and choose **Edit** to tick the lists you want and drag them into order ([The sidebar](navigation.md#the-sidebar)).
Or open the list, choose **List settings…** in its ⋯ menu and tick **Pinned**: on a phone, which has no sidebar, that is the place.
Your first pin keeps the lists that have a line in the sidebar: they are pinned with it.
With the last one unpinned no list has a line.
Pins are your own: a list you make is pinned for you (one an assistant makes, while you have any pinned), and a list someone else made is under **More**, or behind the last line in the sidebar, until you pin it.

**List settings…**, first in the ⋯ menu, has what belongs to the list and, under **Only for you**, what is your own choice about it.
Under **The list**, for the list's owners (who made it) and the owners of its space (in the main space at first the admins), are its name (**Rename…**), who sees it (**Change…**), and how it behaves for everyone who looks at it:

| Setting | What it does |
|---------|--------------|
| Opens on | The Open tab or any of the tabs everyone has here; **The leftmost tab** where none is chosen |
| The Open tab shows | Flat, Plan, By person or By list |
| Tags of a new task | The tags a new task in this list gets |
| Keep tasks | New tasks here are keep tasks |
| Leave out of My tasks | Your list's tasks stay out of My tasks and its count (a someday list) |

Only the first two show at first; the others are offered as "+ Tags of a new task" and so on.
A tab's name and WIP limit are set on the tab itself: **Rename…** or **Edit…** in its menu ([Saving tabs](#saving-tabs)).
At its WIP limit a tab warns, and on Plan the days with that many tasks get a warning sign.
On a wiki page that shows the list, **Opens on**, **The Open tab shows** and the filters belong to that page; the rest is the list's wherever it shows.

**Delete…** is at the foot, for them too.
**Only for you** has **Pinned**, and in a shared list also **Follow this list** and **Show its unassigned tasks in My tasks**.
While something is changed, **Rename…**, **Change…** and **Delete…** wait until you save.
Pages, tasks and pins that name a renamed or moved list follow it.
A page that people outside the list's space read keeps the old name, which then names no list.
Deleting a list keeps its tasks: the dialog asks which list they go to, or offers to close the open ones as won't do.

## Assigning tasks

A task in a shared list can be assigned to one person: who does it.
Assigning never changes who sees or may change the task.
The ways to assign show only once someone else who can be given tasks uses the wiki (not a viewer, a disabled user or a sign-up still waiting for an admin); **Follow** and **By person** show once anyone else uses it, a viewer too.

- In the task's details, type in **Assignee** (`@` lists everyone); in a new task's title, end with `@name`.
- On selected tasks, **Assign…** (or `a`) assigns them all at once, or to **No one**.
- On the board **By person**, drag a card onto someone's section.

When you share one of your own tasks, Zonewiki assigns it to you, so it stays in your My tasks.

### Giving away a task of your own

A private task (in your Inbox or a private list) is yours: **Assignee** shows your name, and it can't be no one's.
To give it to someone else, name them as on any task: in **Assignee**, with **Assign…**, or by dragging the card onto their section.

1. Zonewiki asks which shared list the task goes to, offering the shared lists where that person may change tasks.
2. Choose one: the task is shared there and is theirs.

Everyone who sees that list sees the task from then on, and it can't be made private again; **Cancel** leaves it yours.

If the assignee leaves or loses access to the list, their name shows struck through and the task counts as no one's.
The full rules: [Assigning tasks](../spec/users.md#assigning-tasks).

### News about your tasks

You hear what happens on a task you are assigned, made, or follow: someone gave it to you, commented, mentioned you, closed or reopened it, changed its due date or description, gave it to someone else, or took it.
A start date someone else changes is news only to the assignee, since it moves the task in or out of their **Today**.
Tags, the title and the order are not news.

- **On the card** a mark says what happened, in every list: **new**, **anna commented**, **ben closed it**, **ben moved the date**.
  Opening the task takes the mark away.
- **Updates**, behind the **bell** in the sidebar ([Updates](navigation.md#updates)), holds every task with news, latest first, also those that aren't yours to do.
  Each card says what happened since you last looked ("ben commented twice · anna closed it") and shows the latest comment.
- **Reading**: open the task, or click **Mark read** on its card in Updates; **Mark all read** clears them all.
  **Mark unread** makes one news again, and **Undo** beside the heading takes **Mark all read** back.
- **Follow** in a shared task's ⋯ menu or details gives you its news without making it yours to do.
- **Follow this list**, in a shared list's **List settings…** (in its ⋯ menu), gives you the news of every task in it, also those added later.
  You hear of each task someone else adds: a new one, or one they move there from another list or their Inbox.
  **Unfollow** on one task stops that task's news; unticking **Follow this list** stops the rest.
- **Mentions**: `@name` in a comment or description tells that person, even on a task they have nothing else to do with.
  A name you add when you edit a comment or description tells them too; a name that was already there doesn't tell them again.
- **Mail**: Zonewiki can mail you about your tasks, and send one mail each morning with your news and what is due.
  Nothing is mailed until you tick it in **Settings › Notifications** ([Notifications](teams.md#notifications)).
  A mail marks nothing as read.

## Comments and history

A task's details end with **Comments**: click **Write a comment…** (or `Alt+C`), write, and press `Ctrl+Enter` or **Add**.
A comment is saved at once, not with the task; if it can't be saved, it stays in its field so you can try again, or comes back when you open the task again.
If the task is gone by then, a notice offers **Copy what you typed**.
It can have up to 2,000 characters.
It can use Markdown, links and files.
You can edit (✎) or delete (×) your own comments; the owners of a space can delete anyone's there.
A card shows a speech bubble with the number of comments; its details show the latest three.

**History**, a folded section in the task's details, lists what happened to the task and who did it: created, start and due dates changed, done, reopened, won't do, skipped, assigned, mentioned, shared, moved to another space, added to a list.
Title and tag edits aren't listed; the wiki's git history keeps everything (see [History and undo](history.md)).
A repeating task's history runs across the series; each occurrence keeps its own comments, and **The occurrence before →** leads to the previous one.

## A task's files

Paste, drop or attach a file in a task's description or a comment, and it is uploaded with the task.
The file belongs to the task: whoever sees the task sees the file, and nobody else.
It moves with the task to another list or space, and its link stays the same.

## Tasks on a page

### Showing a task list

Put `[[tasks:]]` on a line of its own, and the page shows a full task list there.
Parameters after the colon choose what it shows:

| Parameter | Example | Shows |
|-----------|---------|-------|
| `list` | `list=shop` | That list, with its tabs and settings; new tasks go into it. A plain name is a list of the page's space; another space's is `list=recipes/todo`, the main space's from a space's page `list=main/shop`. `list=inbox` shows each reader their Inbox, `list=mine` their My tasks with their own tabs, `list=all` All tasks. Without `list`, the box shows All tasks. |
| `tag` | `tag=work,-urgent` | Tasks with these tags, in any list: `,` both, `\|` either, `-` without |
| `assignee` | `assignee=me` | Tasks of that person; `me` is whoever looks, `none` no one |
| `view` | `view=today` | Opens on `open`, `closed` or a tab by its name (`view=next_2_days`); `today` is the tab named Today |
| `group` | `group=person` | How the tab it opens on shows its tasks: `none`, `day`, `person`, `list` |

For example:

```markdown
[[tasks: list=shop view=open]]
[[tasks: tag=garden group=none]]
[[tasks: list=mine view=today]]
[[tasks: assignee=me]]
```

A box uses the tabs and settings of what it shows, the same on every page: a list's, your Inbox's, your My tasks', or those of **All tasks**.
A box without `list` gives a new task the tags set for **All tasks**.

You don't have to type it: the editor's **Task list** button writes it for you, and **List settings…** in the box's ⋯ menu changes it.
The list's page names each page that shows it; removing the box or the page doesn't touch the list.
All parameters: [Task list embed](../spec/tasks.md#task-list-embed).

### Pointing to one task

`[[task:…]]` shows a single task inline as a chip with its checkbox, title, dates and list; you can tick it right on the page.
Type `[[task:` in the editor and pick the task by its title: Zonewiki fills in its id.
A repeating task's chip always shows the current occurrence.

The other way round, a `[[wikilink]]` in a task's title or description lists the task under the page's **Linked tasks**.
**Discuss…** in a page's menu makes such a task from the page, to raise a point on it (see [Discussing a page](pages.md#discussing-a-page)).

## Renaming a tag

Open the tag's view, such as `/tasks?tag=garden`, and choose **Rename tag…** in the ⋯ menu.
Zonewiki renames it on every task and in the pages' `tag=` boxes and links of the spaces you write in; a space you aren't in keeps the old tag.
It's one change in each space, and you can **Undo** each of them in [Changes](history.md#undoing-a-change).
Filter tabs and **Tags of a new task** follow too, where you can change them.
What you can read but not change keeps the old tag, and Zonewiki says so; a tag used only there can't be renamed by you.
Other people's own tabs keep the old name: they change those themselves.
Renaming to a tag that already exists merges the two, after asking.

## Export and import

**Export tasks** in a list's ⋯ menu downloads its tasks as a JSON file, open and closed, with descriptions, comments and history; everyone who sees the list can export it, a viewer too.
**Import tasks…** reads such a file into the list you are in, if you may add tasks to it; you can give the imported tasks a tag of your own, to find them again.
On My tasks or All tasks each task goes into the list it names.
One that names no list you have here goes into your Inbox: private, assigned to no one and tagged `#imported`, so you can filter by the tag and move them together.
Moved into a shared list, a task without an assignee becomes yours, and its readers see the tag.
Private tasks that were in no list go into your Inbox without the tag.
A task already in the wiki is skipped, so importing twice adds nothing, and the notice has **Undo** where you may delete all that was imported.
A plain JSON list such as `[{"title": "Buy seeds"}]` works too.
See also [Your data](your-data.md).
The full rules: [Export and import](../spec/tasks.md#export-and-import).

## Keyboard and touch

Most actions in a task list have a key; `?` shows them all, and [In Tasks](navigation.md#in-tasks) lists them.

On a touch screen:

| Gesture | What it does |
|---------|--------------|
| Tap, tap again | Select (and show a long title); open the dialog |
| Swipe right | Start today |
| Swipe left | Unplan (clear the start date) |
| Long-press and drag | Move the card, onto a day, a section or a place in the order |
| Long-press and let go | Select several |

The full rules: [Touch](../spec/tasks.md#touch).
