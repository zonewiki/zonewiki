# Teams

Zonewiki works for one person, and just as well for a team sharing one wiki.
This page explains how several people use one wiki: signing in, private pages, spaces, groups and roles.
The second half is for admins: adding people, invite links, sign-up and a public wiki.

## Users

A wiki not named yet shows only its setup screen, which asks for the first user's name and password.

A wiki gives each person, each of its **users**, their own user name and password.
Their changes are committed in their name, so a page's history says who wrote what.
An AI assistant they connect acts as them, and sees only what they see ([AI assistants](assistants.md)).
Each user also gets private pages, private notes and private tasks, which no one else sees (a viewer has none: [Roles](#roles)).

An admin adds the users ([For admins](#for-admins), below).
If you run Zonewiki yourself, the first user you make is the admin.

## Signing in

Open the wiki, type your user name or your confirmed mail address in **Name or mail address**, and your **Password**, and click **Sign in**.
A wrong name or password says "Incorrect user name or password.", without saying which one was wrong.

Once signed in, the round button with your initial at the top right opens your **user menu**:
**Changes**, **Watched pages**, **Settings**, **Admin** (for admins only), **Help** and **Sign out**.
**Settings** opens pages that are tabs of each other: **Assistant** ([connect an assistant](assistants.md)), **Password**, **Notifications** (where your wiki sends mail), **Groups**, **Spaces**, and **Usage** for admins.
On a phone the same round button is at the top right, beside the page's breadcrumb, and opens the same menu.

### Notifications

Zonewiki mails you only what you ask for, and only at an address you confirmed.
Where your wiki sends mail, open the user menu, **Settings**, then the **Notifications** tab.
Under **Mail me when**, tick what you want and click **Save**:

- **Mentions**: someone mentions me (@name), on a page or in a task ([Mentioning someone](writing.md#mentioning-someone)), or wants me to see a page ([Telling someone about a page](writing.md#telling-someone-about-a-page)).
- **Tasks**: a task is given to me, someone comments on a task I have, gave or follow ([News about your tasks](tasks.md#news-about-your-tasks)).
- **Each morning**: one mail when the day starts, with what is new on your tasks, which pages mention you, which of [the pages you watch](history.md#watching-pages) changed, and what is due today.
  A morning with nothing new sends nothing.

None is on until you tick it, and nothing is sent until you have a mail address you confirmed.
Every mail's last line leads back to this page, where you turn it off.

Saving the boxes leaves an address you are typing on the same page as it is, and saving the address saves the boxes too.

### Your mail address

Your address is at the top of the same tab.

1. Type your address and your password, and click **Save and send the link** (with an address already there, click **Change…** first).
2. Open the link in the mail Zonewiki sent you, signed in as yourself, and click **Confirm**.
   The link works for a day; **Send the link again** sends a new one.

**Remove my address**, under **Change…** and with your password, stops all mail.
A new address replaces the old one at once, and waits for its own confirmation.
The full rules: [Mail addresses](../spec/users.md#mail-addresses).

Some wikis, a hosted one mostly, ask every account for a confirmed address: there, signed in without one, you land on this tab, which says "Confirm your mail address to go on", until you have confirmed it ([Requiring a mail address](../spec/users.md#requiring-a-mail-address)).

### Changing your password

Choose **Settings** in the user menu, then the **Password** tab (the `?` shortcuts dialog links to it too).
Type **Your password now**, then the new one twice, at least 8 characters, and click **Change password**.

Every other place you were signed in is signed out, so changing your password is also how you end a session someone else got hold of.
An assistant you connected stays connected; you end that on **Connect an assistant**.

Forgot your password? Where the wiki sends mail, click **Forgot your password?** under the sign-in form, type your user name or mail address and click **Send the link**: Zonewiki mails a link to your confirmed mail address, and with it you choose a new password, once, within 24 hours ([Forgot your password](../spec/users.md#forgot-your-password)).
Without mail, or without a confirmed address, ask an admin for a reset link ([Reset links](#reset-links)).

An account several people share (a demo's) has no **Password** tab: see [A shared account](#a-shared-account).

## Where a page lives decides who sees it

In Zonewiki the folder a page is in is the only thing that decides who sees it.
Not its tags, not its links, not its name.

| Where | Who sees and changes it | Mark |
|-------|-------------------------|------|
| `spaces/~/<you>/` | only you | 🔒 |
| `spaces/~/<you>/<name>/`, a private space of yours | only you | 🔒 and its title |
| `spaces/<name>/` | whoever the space's member list takes in | 👥 and its title |
| anywhere else | whoever is in the main space: at first everyone ([The main space](#the-main-space)) | none while everyone is in it, else 👥 and its title |

To anyone who may not see a page, it isn't there: it's left out of search, lists, backlinks and history, and opening its address says there is no such page.
A link to it shows as plain words.
Hover over a page's 🔒 or 👥 mark to see who sees it (in a space some only read, who reads and who writes; in a space that so far takes in only you, "only you so far"); on a phone a line under the title says it.
🔒 always means only you: a space of yours that others could be added to keeps 👥 while you are its only member.

> [!WARNING]
> Private means hidden inside Zonewiki, from other users and their assistants.
> It is not encrypted: whoever has the wiki's folder or its git repository on the server can read everything.

### Your private pages

**Private** in the module switcher (or `g p`) opens your private home, a page only you see.
Link your private pages from it: a link to a page that doesn't exist yet opens the editor for it, in your private folder.
**🔒 Private** at the start of a private page's breadcrumb lists all your private pages, folder by folder ([A folder's pages](navigation.md#a-folders-pages)).

Other ways to make a private page:

- Link to it by its path from any page you write, for example `[[spaces/~/anna/diary]]`.
- Write a link on your private home and click it: the new page is made in your folder.
- File a note into your private folder ([Notes](notes.md)).

On a private page, a link to a page that doesn't exist yet leads to a new page in your folder: saving the page points the link there, and opening it makes the page there, with **Make it shared instead** if you meant a shared one.
To link to a new shared page from a private page, start the name with `/`: `[[/Garden]]`.

You may link to a private page from a shared page.
You see a 🔒 after the link; everyone else sees plain text.

**Notes are always private**: a new note is yours alone until you move it to the wiki.
Files you upload to a private page are private too.

### A space's pages

A folder `spaces/<name>/` is a space: only the people its member list takes in see and change it ([Spaces](#spaces), below).
A wiki that had groups before spaces came has a space for each group's folder, named like it, whose list names the group: whoever is in the group sees its pages.
A new group gets no folder: a group is only people ([Groups](#groups), below).
If you're in a space, it has a pill in the module switcher (`g g`), called by its title, which opens its home page; with several, it says **Spaces** and opens a menu of them (with a field to find one when there are more than ten).

Make a page for the space from a link on one of its pages: there `[[` offers "New page for @dev", and a red link opens the editor of the page in the space (**This new page will be a page of @dev**); **Make it shared instead** makes it a page everyone sees.
A space's pages show 👥 and the space's title (**👥 Dev team**) beside their own, and files you upload to them stay with the space.
The space's title at the start of their breadcrumb lists the space's pages, folder by folder, with **New page here** for whoever writes in it ([A folder's pages](navigation.md#a-folders-pages)), and for a folder in it **Move folder…**, which moves the folder's pages to a folder in another space you write in, asked as a page's move is ([Moving a page to more or fewer readers](#moving-a-page-to-more-or-fewer-readers)).

### Private tasks and lists

Tasks follow the same idea, by list rather than folder:

- A new task starts in your **Inbox**, where only you see it; one made in a task list on a page of the main space or of a space you write in starts in that space's list **general** instead, which the page's readers see ([Making tasks](tasks.md#making-tasks)).
- A list is private, a space's, or shared in the main space, as a page is: a space's list is kept in the space's folder.
  You choose when you make it with **New list…**'s **For**: everyone, one of your spaces, or only you.
  Its owners move it later with **Who sees it…** in the list's ⋯ menu.
- Moving a task into a shared list shares it, and Zonewiki asks first.
  A task you share is assigned to you, unless you say who has it.
- A shared task can't be made private again: others have seen it.

[Tasks](tasks.md#lists) has the details.

## Spaces

A **space** is a folder `spaces/<name>/` with a member list: whoever is in it sees everything in it, its pages, files, lists and history, and no one else does.
**Settings › Spaces** lists the spaces you are in, the main space (the rest of the wiki) first: each by its title, with its member list and the people it comes to, and your role.

### Making a space

**Make a space** asks first who it is for: **With others**, chosen to begin with, makes a space with a member list (below); **Only me** makes a private space (Private spaces, below).

With others, give it a name (lowercase letters, digits and hyphens), a title if it should read otherwise, and who else is in it: type a user, a group (`@family`), `everyone` or `admins`, choose whether they read, write or own, and click **Add**.
As you type, the names that fit are offered, a group's after `@` (your own groups; an admin sees every user and every group): press Tab or Enter, or click one, and it joins the list at once; a comma or a space after a name typed out does the same, and on an admin's page a name that is no user or group is marked before you make the space.
Click **Make the space**: you own it, and Zonewiki opens its home page, which asks what the space is for.
The name is its address for good; the title is what it is called, and can change.
A name that a space has or ever had, or that pages were kept under, is taken.

### Private spaces

A private space is a space of your own beside your private home: a journal, a job search, papers kept apart before they are shared.
Like the rest of Private, only you see it, nobody can be added to it, and an admin has no way into it.

Under **Make a space**, choose **Only me**: the members field goes away.
Give it a name and a title if it should read otherwise, and click **Make the space**: Zonewiki opens its home page, `spaces/~/<you>/<name>/index`, which says that only you see its pages.
The name is checked against your own private spaces alone ("You have a private space journal"); `private`, `main`, `everyone`, `admins`, `shared` and `index` are no space's name.
Another user's private space, or a space with others of the same name, is no matter: nobody else's names are yours to see.
If your Private already has a folder of that name, it becomes the space: its pages stay where they are, now in the space.
Its pages keep showing the lists they showed: `[[tasks: list=todo]]` naming your own list `todo` becomes `[[tasks: list=private/todo]]` first, since in the space a plain name means the space's own list ([the rules](../spec/spaces.md#making-a-private-space)).

A private space has task lists of its own, named `private/<name>/<list>` and seen by you alone.
On one of its pages `[[tasks: list=todo]]` is the space's own list `todo`; where there is none yet, **Create the list #todo** under it makes it there (your assistant can too).
Its tasks are yours as your private tasks are: nobody is assigned or follows them, and they are in **My tasks**.

**Spaces** lists your private spaces under **Only you**, each with **Manage…**: change its title there, or **Remove** it.
Remove asks first ("Journal will be a folder of Private again; its pages stay"), then takes the space away and nothing else: its pages stay, a folder of your Private, still yours alone.
If the space has task lists, the question names them and how many open tasks they hold: they close with it, so nobody sees them while it is removed, and their files stay in its folder.
Making the space again with the same name takes the folder back, and its task lists with it, as they were.
A viewer has no private spaces, and in sharing mode Spaces names none.
Once you have one, **Private** opens a menu of your private spaces ([Getting around](navigation.md#the-module-switcher)).

#### Sharing a private space

When a private space is ready for others, **Share…** under its **Manage…** makes a space with others of it.
Give the new space's name (the private space's to begin with), its title and who else is in it, as on **Make a space**, and click **Share…**:
Zonewiki first says who will see its pages, and which of its task lists go along, with how many tasks; nothing changes until you click **Yes, do it**.
Then the space is made, with you owning it, and the pages move into its folder, `spaces/<name>/`, as **Move folder…** moves a folder: links to them follow, and the images and files they show are copied along.
Its task lists go into the new space too, each task with its comments and history, as **Make shared…** moves a list; your own task lists stay in Private.
Links on its pages to the rest of your Private stay as they are and lead to no page for the others.
A guide in the folder (`AGENTS.md`, `CLAUDE.md`) would steer every member's assistant, so Share… asks you to move or delete it first.
A name that is taken is refused as on **Make a space**.
**Share…** is offered only if you may make spaces.

### Managing a space

If you own a space, **Manage…** beside it changes its **Members** and its **Title**.
Each entry is a user, a group (`@dev`), `everyone` or `admins`, listed with its role beside it to choose: reads, writes or owns (`everyone` never owns); × takes an entry out, and the box under them adds one, offering the names that fit as under **Make a space**.
Owners say who is in the space.
Who reads a space sees all of it and changes nothing there; they can still follow and pin its lists, watch its pages, be mentioned or told of them, and leave it.
Its pages say so below their title, and offer them no Edit, Rename…, Delete…, Commit or Restore; the ⋯ menu keeps History, Watch and Tell….
Its tasks are there for them to read: no **New** in its lists, no box to tick, and a task's menu and dialog only open it and copy its link.
Someone named twice, say by name to read and through a group that writes, writes.
Taking someone out, letting someone in, or changing who only reads, asks first: it names who loses or gains the space, who will read it but no longer change it, and who will change it now; click **Yes, do it** to make the change.
A space always keeps an owner: name another before you take out the last one.
Admins manage every space, also those they aren't in, without seeing their pages.
Under **Manage…** everyone in the space, owner or not, also sees the latest changes to its member list: when, who made them, and who was added, taken out or given another role, so an admin who adds themselves is seen to.

### Listing a space

A space is hidden from everyone who isn't in it, its name too.
So that a space for a topic can be found before a second one is made, its owners can tick **Listed** under **Manage…** and click **Save**: every user then sees its title, its name and its owners on **Settings › Spaces** (an owning group is said as "a group", without its people), under **Listed spaces**, and nothing in it.
Its pages, lists and history stay closed, and it shows up nowhere else.
To be let in, click **Ask to join** in its row: its owners are told who asks, on their **Updates** and by mail if they turned on mail for mentions, and the row says **Asked**.
An owner who wants you in adds you under **Manage…**.
You can ask once a day, and again once its members change.
An admin can turn listing off for the whole wiki (below).

### Leaving a space

If the member list names you, **Leave…** takes you out, unless you are its last owner.
If you are in a space only through a group, `everyone` or `admins`, leave that instead, or ask its owners.

### Archiving a space

**Archive** under **Manage…** keeps a space that has done its work for reading: nobody changes anything in it, its owners neither, and nothing moves in or out.
Its members still read and search its pages; it leaves the **Spaces** menu for **Archived** on **Spaces**, and a page of it says under its title that it is archived.
Its owners still change its members and title, and **Unarchive** it under **Manage…**, which gives everyone their role back as it was.
A listed space that is archived isn't shown under **Listed spaces** until it is unarchived.

### Removing a space

**Remove…** under **Manage…** asks what becomes of the space's pages: **Delete them**, or move them to another space you write in, into a folder there.
Links to them on that space's pages follow; links on the pages of other spaces keep the old address.
Zonewiki asks once more, saying who loses them.
If the space holds uploaded files, it says that they stay closed with it and come back if it is restored.
If you alone are in the space, it also says that an admin can restore it later and add members, who then read its pages' past and open its files; where **Make private…** would be done, it names that as the way to take the pages along for good (it deletes the files they don't show).
A space's task lists close with it, and so do tasks in no list: the question names the lists and counts those tasks and the open ones.
Nobody sees them while the space is removed, its members neither, and **Restore the space…** brings them back as they were.
If its task files can't be read, Remove names the file or folder and removes nothing until it is fixed.
If a page in it can't be read, Remove says so, naming the space's folder, and deletes or moves nothing.
If its folder holds files that aren't pages and aren't kept in the history (a file not yet committed, or any where the wiki keeps no history), Remove says so and changes nothing, as removing the folder would lose them: an admin moves or removes them on the server first (the server's log names them), so anyone else is told to ask one.
The rest of the folder is deleted whole or not at all: if part of it can't be read, or something in it changes meanwhile, nothing more is deleted, and after a move Remove says the pages moved but nothing else was deleted.
The files uploaded to the space stay with it, also those that deleted pages showed, and nobody is served them while it is removed; moved pages take copies of the ones they show.
A removed space is kept, closed: its members find it under **Ended** on **Spaces**, with its **Changes** and **Deleted Pages**, and nothing in it changes any more, its member list neither.
It is listed nowhere else, and its name stays taken.
[Spaces in the spec](../spec/users.md#making-and-managing-a-space) has the full rules.

### Making a space private

**Manage…** of a space you own offers **Make private…**: the space becomes a private space of yours with the same name and title.
It is done only while you are the only one in the space, named in its member list as its owner: not with a group, `everyone` or `admins` in its list, even one that takes in only you.
Otherwise it says what is in the way and what to do first.
Zonewiki asks first, then moves its pages into your Private (`spaces/<name>` → `spaces/~/<you>/<name>`), links following, and its task lists with their tasks, comments and history, and removes the space as one with nothing in it is removed: its name stays taken, and its history stays with you under **Ended**.
The question names the lists and counts their tasks: in your private space nobody is assigned to them or follows them any more, and the people who were in the space no longer see them.
If someone was added to the space meanwhile, nothing moves.
A space made private is never restored, not even by an admin, so nobody added to it later reads its pages' past.
Under **Ended** it is marked **closed for good by its owner: it can't be restored**, and offers no **Restore the space…**.
Tasks in no list, a task file that can't be read, or files in its folder that aren't pages and aren't kept in the history (as for **Remove…**; its uploads too, since it deletes the files its pages don't show) stop it before anything moves; a private space of that name, or a folder of that name in your Private that holds pages, is in the way too, and Zonewiki says so.
A folder there that holds no pages, only uploads or other files (what **Share…** leaves behind), is no obstacle: it becomes the private space's folder again.
If making it private stops after the pages have moved, Zonewiki says so (where such a file was put in its folder meanwhile, too), and names the lists still in the space, which stays yours alone and isn't removed while it holds any ([the full rules](../spec/spaces.md#making-a-space-private)).
For a space without lists: remove the space on **Spaces**, then make the space again under **Make a space** with **Only me** and its name, and the folder becomes the private space.

### Restoring a space

An owner of a removed space, or an admin, finds **Restore the space…** on its row under **Ended**.
Zonewiki asks first, naming who will see it again; then it is back as it was, listed and written in by its members, with its files.
Its pages don't come back by themselves: restore the ones you want from its **Deleted Pages**.
An assistant's connection that was given the space before it was removed doesn't get it back: change the connection.

### The main space

Everything outside `spaces/` is the **main space**, called Wiki unless its owners give it another title.
At first everyone is in it (`everyone`) and the admins own it (`admins:owns`), so every user reads the shared pages, as before spaces.
It is listed first on **Settings › Spaces**, and its owners change its member list with **Manage…** like any space's.
Taking `everyone` out narrows it: Zonewiki asks first, naming who loses it and how many pages they no longer see.
Who isn't in the main space doesn't see its pages, lists, history or uploads; the wiki's guide they still read, and the wiki opens on their private home.
The main space can't be removed, and its last owner can't leave it.

## Groups

A **group** is a set of users with a name, such as `dev` or `q3-plan`, and nothing else: it has no folder, pages or lists of its own.
A space's member list can name a group (`@dev`), and then whoever is in the group is in that space, as people come and go.
A group can also be made of other groups.

### Seeing your groups

**Settings** in the user menu, then the **Groups** tab, opens the Groups page.
It lists the groups you are in or own: who is in each, its owners, and the spaces you are in that name it.

### Making a group

Anyone who may write can make a group, without waiting for an admin.
Under **Make a group**, type a name (lowercase letters, digits and hyphens, at most 40; not `private`, `main`, `everyone`, `admins` or `shared`, which stand for places and people), pick the other people, and click **Make the group**.

You are in the group and are its **owner**, so you say who else is in it.
The group is in no space yet: a space is the group's people's once its member list names the group.
A name another group has can't be used.

People are picked rather than typed blind: as you type, Zonewiki offers matching users, and each pick becomes a pill with × to remove it.

### Owning a group

An owner sees **Manage…** beside the group, with **People** and **Owners**.
Change them and click **Save**.

- Taking someone out asks first ("Yes, take out bob"): they leave the spaces they were in only through the group, at once.
- A group always keeps an owner: to step down, name another owner first.
- An owner doesn't have to be in the group.

### Leaving a group

Click **Leave…** beside a group, then **Leave dev**.
You leave the spaces you were in only through it, at once; its owners can put you back.

**Leave…** isn't there for a group you manage (take yourself out under **Manage…**), for a group without owners (an admin's), or for a group you are in only through another group.

### Renaming a group

Under **Manage…**, change **Name** and click **Rename**.
Every space that names the group names the new name instead, so its people stay where they were.
Nothing moves.
The old name is free afterwards, and a group made with it later is in none of those spaces.

### Ending a group

**Remove** at the foot of **Manage…** ends a group: its name comes off its people, and every space's member list that named it no longer does.
A space's pages stay where they are, for its other members; a space the group alone owned is left without an owner.
A group another group is made of is an admin's to remove.

### Groups made of groups

When two teams share something, an admin can make a larger group out of them instead of naming everyone twice.
Under **A group of groups** on the Groups page, type a name, the groups it includes, and click **Make a group of groups**.
Whoever is in `dev` or `design` is then in `product` too, including anyone who joins a team later.

An admin changes what a group includes with **Everyone in** under its **Manage…**.
Taking a group out takes its people out of the spaces they were in only through the larger group.

## Moving a page to more or fewer readers

Because the folder decides who sees a page, moving a page is how you share it, or take it back.

Whoever writes both where the page is and where it goes can move it, to more people or to fewer.
**Share…** in the ⋯ menu offers the spaces you write in: each space you are in, your private folder and the main space, each with who will see the page and who no longer will.
Choose one and click **Share**.
(On a private page whose only other place is the main space, the entry is **Make shared…**.)
The page moves, and so do the files it shows; links to it follow on every page and task whose readers all see where it went: in the space it goes to, on its members' private pages and tasks and on yours.

A plain rename into another place works too: Zonewiki says who will see the page and who no longer will, and asks **Yes, move it**.
So does **Move to wiki** for a note that leaves your private folder, and **Move folder…** on a folder's page list, which moves all the folder's pages at once: choose the space and the folder's name there.

Links to it anywhere else, also in the space it left, keep the old name and lead nowhere: nobody there learns where it went, and nothing is written in a space you may not be in ([Links](../spec/editor.md#links)).
Those left out keep the versions up to the move in the history, and find the page in **Deleted Pages**, from where whoever writes in the space it left can bring back its last version there as a separate page ([Deleted pages](history.md#deleted-pages)).
[The full rules](../spec/users.md#who-may-move-a-page-to-another-space) are in the spec.

## Assigning tasks

A shared task can be assigned to one user, who does it.
Assign it in the task's dialog (**Assignee**), or end a new task's title with `@name`, as in `Call the printer @ben #work`.
Filter a list with `@anna`, `@me` or `@none`.
Assigning never changes who sees a task.
A private task is yours; to give it to someone else, name them and choose the shared list Zonewiki then asks for ([Giving away a task of your own](tasks.md#giving-away-a-task-of-your-own)).
[Tasks](tasks.md) explains assigning, My tasks and the news on your tasks.

## Roles

Each user has a role:

| Role | Can |
|------|-----|
| admin | everything an editor can, plus manage users, every group and every space, and write the wiki's guide |
| editor | read the spaces they are in, change what a space lets them write (a space may let them only read), and have private pages, notes and tasks (the default) |
| viewer | read everything in the spaces they are in, and change nothing, not even private pages or notes |

A viewer sees no Edit button, no Private or Notes, and no New task.
A viewer can still watch pages, and have a mail each morning of those that changed, and be told when a page mentions them: **Settings**, **Notifications**.
Someone who needs notes or tasks of their own should be an editor.

An admin is not a superuser.
No one, an admin neither, sees another user's private pages, notes or tasks, or the pages of a space they aren't in.
An admin manages every space without being in it; to read one, they have to put themselves on its list, which its members see.
The role is the account's; who owns a space is said by the space's member list, and an admin owns a space only where it names them or `admins`.

## For admins

### The Admin page

**Admin** in the user menu opens the Admin page, which only admins see.
Its **Users** tab lists every user with their role and groups.
"MCP" beside a name means they have an assistant token, **Disabled** or **Waiting for approval** that they can't sign in.

In each row you can:

- change the **Role** and click **Save**;
- set their **Groups** (only groups there are; new groups are made on Groups) and click **Save**;
- open the **⋯** menu at the row's end to **Disable** them, **Reset password**, or **Remove…** them;
- **Enable** a disabled user, or **Approve** someone who signed up, with the button beside the menu.

You can't disable or remove yourself here, so you can't lock yourself out; another admin can.
You can change your own role, as long as another admin remains: a wiki always keeps one admin.

### The wiki's timezone

The Admin page's **Wiki** tab has the wiki's **Timezone**.
It decides when the wiki's day begins for everyone: what counts as due today in a mail or an assistant's answer, the times in a page's history, and the morning the morning's mail goes out (from 7:00).

Type a name such as `Europe/Vienna` or pick one from the list, or click **Use this browser's** to take the one you are in, then **Save**.
The page shows what time it is in the wiki, so you see at once whether it is right.
Save the field empty to go back to the server's time.
The full rules are in [The wiki's timezone](../spec/users.md#the-wikis-timezone).

### Listed spaces

The **Wiki** tab also has **Owners may list a space**, on unless you turn it off.
Off, no space is shown to anyone who isn't in it, even one its owners listed, and **Manage…** no longer offers **Listed**; on again, the spaces listed before are listed again.

### Usage

**Settings** in the user menu has a **Usage** tab for admins.
It shows how much the wiki is used over the last 7 days, the last 30 days and the last 8 weeks:
people active, sign-ins, pages shown, searches, changes to pages and to tasks, and what assistants changed and called.
**Last active** lists each user with the last day they used the wiki, themselves or through their assistant.
**By day** has the same counts for each day.

Zonewiki counts how many, never what: no page, no task and no search's words are kept, and of a user only that day.
The counts go back 8 weeks and are kept in the wiki's `.zone/usage/` folder, outside its history.
Whoever runs the server your wiki is on can read the numbers (not the names) to see how much it is used.
What each count means is in [What is counted](../spec/users.md#what-is-counted).

### Adding users

Add people with an invite link, or let them sign up themselves.
There is no field for typing someone else's password: you never know it.

### Invite links

Under **Invite someone**, type a user name, pick a role, and click **Make an invite link**.
Copy the link and send it any way you like: Zonewiki doesn't mail it, and shows it only once.

The link works once, within 7 days.
It opens a page that greets them by name and asks for a password twice; **Join** makes the account and signs them in.
Opening the link alone changes nothing, so a mail scanner can't use it up.

Open links are listed under **Open links**, with **Revoke** to take one back.
A new link for the same name replaces the old one.
A link stops working when the admin who made it is no longer an admin (made an editor, disabled or removed), and stays ended if they become admin again: make a new one then.

### Sign-up

Sign-up lets people ask for an account with their mail address.
Whoever runs the server turns it on and sets up mail ([Running Zonewiki yourself](self-hosting.md)).
When it's on, the login page links to it and the Users tab says so.

They type their address and click **Send the link**; the mail's link, valid 24 hours, asks for a user name and password (**Make my account**).
Three settings shape it: `signup-domains` takes only addresses at your domains, `signup-role` makes new accounts `viewer` (the default) or `editor`, and `signup-approval = yes` holds each account until you click **Approve** on the Users tab.
To turn someone down, remove them.

### Reset links

Where the wiki sends mail, a user with a confirmed address gets a reset link themselves (**Forgot your password?** on the sign-in page); a mailed link replaces one you made.
Click **Reset password** in a user's **⋯** menu, **Copy** the link and send it to them; it works once, within 24 hours.
Setting a new password with it signs them out everywhere and ends the connections of the assistants they allowed.

> [!NOTE]
> A reset link sets the password for whoever opens it, you included.
> So an admin could take over an account, but not unnoticed: the user's old password stops working.

### Disabling and removing users

**Disable**, in a user's **⋯** menu, stops someone signing in and stops their assistant's token; their pages and tasks stay as they are.
**Enable** undoes it.

**Remove…** asks first, then removes the account.
Their private pages, notes and tasks stay in `spaces/~/<name>/`, seen by no one; someone added again under that name gets them back.
Their open invite or reset link goes too.

Tasks still assigned to a disabled user or a viewer show under their name as "2 open tasks to hand on", linked to the list where you select them and **Assign…** them to someone else.

### A shared account

For a demo, or a screen in the office, several people sign in to one account with one password.
Mark it with `./run.sh user shared NAME`, so that none of them locks the others out:
The **Password** tab is gone from its **Settings**, and **Connect an assistant** offers no token to make or revoke.
You set its password and token with `./run.sh user passwd NAME` and `./run.sh user token NAME`.

Each assistant that signs in through the browser is still a connection of its own.
A shared account can be an editor or a viewer, never an admin, and the **Users** tab marks it **shared**.
`./run.sh user shared NAME --remove` makes it one person's account again.
The full rules: [Shared accounts](../spec/users.md#shared-accounts).

### Mail addresses

A user's mail address is used for task mails and to tell sign-ups apart.
Where the wiki sends mail, the **Users** tab has a field for it under each name: type the address and click **Save**.
Zonewiki mails that address a link, and no other mail goes there until its owner opened the link and confirmed; until then the row says **not confirmed yet**.
Users set their own the same way ([Your mail address](#your-mail-address)).
Sign-up records an address as confirmed, and so does the command whoever runs the server uses (below).
Without a confirmed address a user gets no mail.

### Who changes guides

Guides are the pages assistants follow: `wiki-guide`, and a folder's `AGENTS.md` or `CLAUDE.md` ([The wiki guide](wiki-guide.md)).
Only an admin may change the wiki's guide, because whoever writes it steers everyone's assistant.
A space's guide can be changed only by the space's owners, an admin who isn't one neither; a folder's guide outside `spaces/` is the main space's owners'.
While a guide can't be read for a moment (its file can't be opened on the server), the pages it might take in can be changed only by who may change the guide: the others are told to try again.

### Commands for self-hosting admins

If you run Zonewiki yourself, you can manage users from the server's command line as well.
These edit the wiki's settings file directly, so they need access to the server rather than the admin role.
Use `./run.sh user …` in the repository, or `zonewiki user …` without the container.

| Command | Does |
|---------|------|
| `./run.sh user add anna` | adds a user, asking for their password; the first user is an admin |
| `./run.sh user add ben --role viewer` | adds a viewer (or `admin`, `editor`) |
| `./run.sh user invite ben --role viewer` | prints an invite link |
| `./run.sh user reset anna` | prints a reset link |
| `./run.sh user passwd anna` | sets a new password |
| `./run.sh user role ben editor` | changes a role |
| `./run.sh user group ben +dev -design` | puts them in a group or takes them out |
| `./run.sh user email ben ben@example.org` | sets their mail address (`--remove` takes it out) |
| `./run.sh group includes product +dev +design` | makes a group of groups |
| `./run.sh group owners q3-plan +anna` | gives a group an owner |
| `./run.sh space add garden +anna:owns +@family` | makes a space |
| `./run.sh space members garden +ben:reads -anna` | changes a space's member list (`main`: the main space) |
| `./run.sh space title garden Our garden` | changes a space's title |
| `./run.sh space list` | lists the spaces and their member lists |
| `./run.sh user disable ben` | disables them (`user enable` undoes it) |
| `./run.sh user shared demo` | marks an account several people sign in to (`--remove` undoes it) |
| `./run.sh user remove ben` | removes them; their private files stay |
| `./run.sh user list` | lists users, roles and who is disabled |

[Running Zonewiki yourself](self-hosting.md) covers the settings file and the rest of the commands.

## A public wiki

A wiki can also be shown to people who aren't signed in, called **visitors**.
Whoever runs the server sets this where Zonewiki is started (in `.env`, or as an environment variable for the binary: [Where settings live](self-hosting.md#where-settings-live)), not an admin in the browser:

| `ZONE_PUBLIC` | Visitors can |
|---------------|--------------|
| unset or `off` | nothing: everyone signs in (the default) |
| `view` | read the shared pages, search them and see their history |
| `edit` | also edit pages, make new ones and tick checkboxes |

Visitors see only the main space, and only while `everyone` is in it: never tasks, notes, private pages or the pages of other spaces.
They can't upload, rename, delete or change a guide.
Their edits are saved as "anonymous".
A **Sign in** button at the top right lets users sign in as usual.

> [!WARNING]
> Everything shared is public then, with its whole history, and so is every uploaded file in the shared `_assets/` folder for whoever knows its name.
> Keep what isn't for everyone in private folders or spaces.
> A wiki strangers can edit should have a rate limit in the reverse proxy in front of it.
