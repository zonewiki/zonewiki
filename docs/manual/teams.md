# Teams

Zonewiki works for one person, and just as well for a team sharing one wiki.
This page explains how several people use one wiki: signing in, private pages, spaces, groups, roles and share links.
The second half is for admins: adding people, invite links, sign-up and a public wiki.

## Users

Each person who uses a wiki is a **user**, with their own user name and password.

- Their changes are saved in their name, so a page's history says who wrote what.
- An AI assistant they connect acts as them, and sees only what they see ([AI assistants](assistants.md)).
- They get private pages, notes and tasks that no one else sees (a viewer has none: [Roles](#roles)).

An admin adds the users ([For admins](#for-admins)).
A new wiki first asks for its first user's name and password, and who it is for ([A new wiki](getting-started.md#a-new-wiki)): that user becomes the admin.

## Signing in

Open the wiki, type your user name or confirmed mail address and your **Password**, and click **Sign in**.

Once signed in, the round button with your initial opens your [user menu](navigation.md#the-user-menu).
Its **Settings** has the tabs **Assistant**, **Password**, **Notifications**, **Appearance**, **Groups** and **Spaces** (and **Usage** for admins).

### Notifications

Zonewiki mails you only what you ask for, and only at an address you confirmed.
If your Settings has no **Notifications** tab, the wiki sends no mail: ask whoever runs the server ([Mail](self-hosting.md#mail)).

Open **Settings**, then the **Notifications** tab, and tick what you want under **Mail me when**; each tick is saved at once, that box alone:

- **Mentions**: someone mentions you (@name) on a page or in a task ([Mentioning someone](writing.md#mentioning-someone)), or wants you to see a page ([Telling someone about a page](writing.md#telling-someone-about-a-page)).
- **Tasks**: a task is given to you, or someone comments on a task you have, gave or follow ([News about your tasks](tasks.md#news-about-your-tasks)).
- **Each morning**: one mail with what is new on your tasks, the pages that mention you, the [pages you watch](history.md#watching-pages) that changed, and what is due today.
  It lists the [guides](wiki-guide.md#find-and-edit-a-guide) others changed too.
  A morning with nothing new, or with a changed guide alone, sends nothing.

All are off until you tick them.

### Your mail address

Your address is at the top of the **Notifications** tab.

1. Type your address and your password, and click **Save and send the link** (to change an address, click **Change…** first).
2. Open the link in the mail Zonewiki sent you, signed in as yourself, and click **Confirm**.
   The link works for a day; **Send the link again** sends a new one.

A new address replaces the old one at once, and waits for its own confirmation.
**Remove my address**, under **Change…**, stops all mail.

Some wikis require a confirmed address: until you have one, they open this tab.
The full rules: [Mail addresses](../spec/users.md#mail-addresses).

### Changing your password

Open **Settings**, then the **Password** tab.
Type **Your password now**, then the new one twice (at least 8 characters), and click **Change password**.
You are signed out everywhere else, so this also ends a session someone else got hold of.
Your assistants can still act as you: to stop them, end their connections and revoke your token on the **Assistant** tab of **Settings**.
[Share links](#share-links) made with your account stay open too.
Only if a reset link for you is open do the connections and share links end with the change.
Revoke the links you don't know, or ask an owner of the space, who sees them all under **Manage…**.

Forgot your password?
Where the wiki sends mail, click **Forgot your password?** under the sign-in form and type your user name or mail address.
Zonewiki mails a link to your confirmed address; it sets a new password once, within 24 hours.
Otherwise, ask an admin for a [reset link](#reset-links).
Setting a new password with either link disconnects the assistants you connected and ends the share links you made.
So does a change on the **Password** tab while such a link for you is open.
An assistant's token keeps working: revoke it on the **Assistant** tab.

An account several people share has no **Password** tab ([A shared account](#a-shared-account)).

## Where a page lives decides who sees it

In Zonewiki the folder a page is in is the only thing that decides who sees it, not its tags, its links or its name.
The one exception is a [share link](#share-links), where your wiki has them on: it shows a page to people without an account.

| Where | Who sees and changes it | Mark |
|-------|-------------------------|------|
| `~/<you>/home/` | only you | a lock |
| `~/<you>/<name>/`, a private space of yours | only you | a lock and its title |
| `<name>/` | the people on the space's member list | two people and its title |
| `main/` | whoever is in the main space: at first everyone ([The main space](#the-main-space)) | none while everyone is in it, else two people and its title |

To anyone who may not see a page, it isn't there: it's left out of search, lists, backlinks and history, and its address says "There is no such page, or you can't see it."
A link to it shows as plain words.
The line above a page's title says who reads and who writes it; click a space's to open its home.
A lock always means only you: a space of yours that others could join shows two people even while you are its only member.

> [!WARNING]
> Private means hidden inside Zonewiki, from other users and their assistants.
> It is not encrypted: whoever has the wiki's folder or its git repository on the server can read everything.

### Your private pages

**Private** in the sidebar, the filled lock (or `g p`), opens your private home, a page only you see.
It is in your default private space, which is called Private until you give it another title under **Settings › Spaces**; the sidebar then says that title, a phone's tab still **Private**.
**Private**, or the title you gave it, at the start of a private page's breadcrumb lists all your private pages ([A folder's pages](navigation.md#a-folders-pages)).

To make a private page:

- Write a link on your private home or another private page, and click it: the new page is made in your private folder.
- Link to it by its path from any page, for example `[[/~/anna/home/diary]]`.
- File a note into your private folder ([Notes](notes.md)).

How links between private and shared pages work: [Links between private and shared pages](pages.md#links-between-private-and-shared-pages).

**Notes are always private** until you move them to the wiki.
Files you upload to a private page are private too.

### A space's pages

A folder `<name>/` is a space: only the people on its member list see and change it ([Spaces](#spaces)).
The space you are in has a line in the sidebar (`g g`) that opens its home page.
With many, the **⋯** beside **Spaces** opens the others, and you can choose which have a line ([The sidebar](navigation.md#the-sidebar)).
You open a space without a line from that menu too.

- To make a page in a space, link to it from one of the space's pages and click the link ([Links between private and shared pages](pages.md#links-between-private-and-shared-pages)).
- Above its title, a space's page says who sees it, such as **Dev team: anna and bo see this page.**
  Files you upload to it stay in the space.
- The space's title at the start of the breadcrumb lists its pages, with **New page here** and, on a folder, **Move folder…**.

### Private tasks and lists

Tasks follow the same idea, by list rather than folder:

- A new task starts in your **Inbox**, which only you see.
  A task made in a task list on a shared page or a space's page goes to that space's list **general** instead ([Making tasks](tasks.md#making-tasks)).
- A list is private, a space's, or the main space's, as a page is: you choose with **For** when you make it.
- Moving a task into a shared list shares it, and Zonewiki asks first.
  A shared task can't be made private again.
- Assigning a task never changes who sees it ([Assigning tasks](tasks.md#assigning-tasks)).

[Lists](tasks.md#lists) has the details.

## Roles

Each user has a role:

| Role | Can |
|------|-----|
| admin | everything an editor can, plus manage users, every group and every space, and write the wiki's guide |
| editor | read the spaces they are in, write where a space lets them (a space may let them only read), and have private pages, notes and tasks (the default) |
| viewer | read the spaces they are in and change nothing, not even private pages or notes |

A viewer sees no Edit button, no Private or Notes, and no New task, but can still watch pages and get mail (**Settings › Notifications**).
Someone who needs notes or tasks of their own should be an editor.

An admin is not a superuser:

- No one, not even an admin, sees another user's private pages, notes or tasks, or the pages of a space they aren't in.
- An admin manages every space without being in it; to read one, they must add themselves to its member list, which its members see.
- An admin owns a space only where its member list names them or `admins`.

## Spaces

A **space** is a folder `<name>/` with a member list: whoever is on it sees everything in it (pages, files, lists and history), and no one else does, but for what a member shows by a [share link](#share-links).
**Settings › Spaces** lists the spaces you are in, each with how many people are in it and your role.
To see who they are, click **Manage…** beside a space you own, or the number of people in any other.
If the page says that the spaces couldn't all be read, some of yours may be missing for a moment: nothing is lost, so load it again a little later, and tell whoever runs Zonewiki if it stays.

### Making a space

1. Click **New space** and choose who it is for: **With others** (the default) or **Only me** (a private space, below).
   The choice is for good: a private space never gets members, and a space with others never becomes a private one.
2. Give it a name (letters, digits and hyphens) and, if you like, a title.
3. Add who else is in it: type a user, a group (`@family`), `everyone` or `admins`, choose whether they read, write or own, and click **Add**.
   With nobody added you are in it alone so far, but an admin sees that it exists and can add people; for something private, choose **Only me**.
4. Click **Make the space**.

You own the new space, and Zonewiki opens its home page.
While the space has no other pages, its home offers **Import pages** ([Importing notes](importing.md)).
The name is the space's address for good, and can't be reused, even after the space is removed (only a private space's name is free again, once you delete it for good).
The title can change.

### Private spaces

A private space is a space of your own beside your private home, such as a journal or a job search.
Only you see it, nobody can be added to it, and an admin has no way into it.

- To make one, click **New space** and choose **Only me**.
- It has task lists of its own, seen by you alone.
- It has a line in the sidebar, under **Private**.

**Settings › Spaces** lists your private spaces under **Only you**, each with **Manage…** to change its title or **Close…** it.
Close asks first, then keeps everything in the space but shows it to nobody, you included.
It is listed under **Closed** on the same page: **Reopen…** brings it back as it was, to you alone, and **Delete for good…** [erases it](#deleting-a-space-for-good).
An admin sees the name of a closed private space and that it is yours, never what is in it, and can reopen it for you or delete it for good.

Your default private space is the first under **Only you**, called **Private** until you change its title.
It can't be closed: your notes and your Inbox are kept there.
Its address stays `/private` and a search finds it with `in:private`, whatever its title.

The full rules: [Private spaces](../spec/spaces.md#what-a-private-space-is).

#### Sharing something private

To share something from a private space, move it into a space with others:

- **Pages:** click the space in the breadcrumb of one of its pages, then **Move folder…** ([Moving a page into a folder](pages.md#moving-a-page-into-a-folder)).
  For a single page, use **Move to space…** in its ⋯ menu.
- **A task list:** choose **List settings…** in its ⋯ menu, then **Make shared…** ([Lists](tasks.md#lists)).

Zonewiki says who will see it before anything moves.

### Managing a space

If you own a space, **Manage…** beside it changes its **Members** and its **Title**.

- Each member is a user, a group (`@dev`), `everyone` or `admins`, with a role: reads, writes or owns (`everyone` never owns).
  - `everyone` is every user of the wiki, also those who join later.
    In the main space of a [public wiki](#a-public-wiki) it lets in visitors too.
  - `admins` is whoever is an admin, now or later.
  - `@dev` is whoever is in the group, now or later ([Groups](#groups)).
- Someone named twice gets the larger role: read by name and write through a group means they write.
- Changing who is in, or who only reads, asks first, naming whom it affects; click **Yes, do it**.
- If the list was changed since you opened the page, nothing is saved: Zonewiki shows the list as it is now, and you make your change again.
- A space always keeps an owner: name another before you take out the last one.
- To have a space to yourself again, take the others out.
  Moving its pages into a private space [leaves old versions and files](#moving-a-page-to-more-or-fewer-readers) with the others.
- Everyone in the space sees its latest member changes, under **Manage…** or the number of people, so an admin who adds themselves is seen.

People who only read a space see all of it and change nothing.
They can still watch its pages, follow and pin its lists, be mentioned, and leave the space.

### Listing a space

A space is hidden from everyone outside it, even its name.
So that people can find it, an owner can tick **Listed** under **Manage…** and click **Save**.
Every user outside it then sees its title, name and owners under **Listed spaces** on **Settings › Spaces**, and nothing else of it.
Admins find it under **Other spaces** instead, with every space they aren't in.

To join a listed space, click **Ask to join** in its row.
Its owners get a note on **Updates** (and a mail, if they turned on mail for mentions), and an owner who agrees adds you under **Manage…**.
You can ask once a day, and again once its members change.

### Leaving a space

If the member list names you, **Leave…** takes you out, unless you are its last owner.
If you are in a space only through a group, `everyone` or `admins`, leave that instead, or ask its owners.

### Archiving a space

**Archive** under **Manage…** keeps a finished space for reading: nobody changes anything in it, not even its owners.

- Its members still read and search its pages, which say they are archived.
- It moves to **Archived** on **Settings › Spaces**, and isn't listed.
- Its owners can still change its members and title, and **Unarchive** it, which gives everyone their role back.

### Closing a space

**Close…** under **Manage…** puts a space away: everything in it is kept, but nobody can open it, its members and owners included.
To keep it readable for its members, [archive it](#archiving-a-space) instead.

Zonewiki asks first, naming who loses sight of the space, and its task lists and open tasks.
Its owners and the admins then find it under **Closed** on **Settings › Spaces**, where they can [reopen it](#reopening-a-space) or [delete it for good](#deleting-a-space-for-good); to everyone else it isn't there.

The full rules: [A space closed](../spec/spaces.md#a-space-closed).

### Reopening a space

An owner of a closed space, or an admin, finds **Reopen…** beside it under **Closed**.
Zonewiki asks first, naming who will see it again; then it is there as it was, with its members, pages, lists and files.
An assistant connection limited to the space before doesn't get it back: change the connection.

### Deleting a space for good

A closed space can be erased, with its pages, files, tasks and their whole history.
This can't be undone, not even by an admin.

1. [Close the space](#closing-a-space) if it is still open.
2. On **Settings › Spaces**, under **Closed**, click **Delete for good…** beside it.
3. Read what goes and what stays, type the space's name and click **Delete for good**.

The owner of a space can do this, and an admin.
Some things stay, or are lost elsewhere:

- Backups, exports and clones made before still hold the space.
- Pages and tasks moved out of it stay where they are now.
- Pages and tasks elsewhere that show a file kept in it lose that file.
- Pages and tasks moved into it from another space keep their older versions, and the files those pages show, in that space.

After a user is removed, an admin finds their private spaces and their home under **Closed** too, each by its name and whose it was, never what is in it.
Until they are deleted, a user added again under the same name gets them back.

The full rules: [A space deleted for good](../spec/spaces.md#a-space-deleted-for-good).

### The main space

Everything in `main/` is the **main space**, called Wiki unless its owners give it another title.
At first everyone is in it and the admins own it, so every user reads the shared pages, unless the wiki was set up with **Just me** ([Adding the main space](#adding-the-main-space)).
Its owners change its member list with **Manage…** on **Settings › Spaces**, like any space's.

Taking `everyone` out narrows it, and Zonewiki asks first, naming who loses it.
People outside the main space don't see its pages, lists, history or uploads, and the wiki opens on their private home.
They still read the wiki's guide ([Who may change guides](wiki-guide.md#who-may-change-guides)); an admin among them also sees its earlier versions and can bring one back.
The main space can't be removed, and its last owner can't leave it.

### Adding the main space

In a wiki set up with **Just me**, nobody is in the main space, so it isn't shown.
An admin adds it when there is something to share:

1. Open **Settings › Spaces** and click **Add the main space…** at the top.
2. Choose who is in it first: **Everyone who uses this wiki**, or **Only people I choose**, which starts with you alone: you then add the others under **Manage…**.
3. Click **Add it…**.
   Zonewiki asks first, saying who will see the main space and how many pages are in it.

**Wiki** is then in the sidebar of everyone who is in it.
Your private pages stay private: [move a page](#moving-a-page-to-more-or-fewer-readers) to share it.

> [!WARNING]
> You can't remove the main space again, only take people out of it.

You can also share without it: [make a space](#making-a-space) for the people who need it.

The full rules: [A wiki for one person](../spec/spaces.md#a-wiki-for-one-person).

## Groups

A **group** is a set of users with a name, such as `dev` or `q3-plan`, and nothing else: it has no folder, pages or lists of its own.
A space's member list can name a group (`@dev`), and then whoever is in the group is in that space, as people come and go.
So whoever changes the group, its owners or an admin, also decides who gets into the space.
A group can also be made of other groups.

### Seeing your groups

**Settings › Groups** lists the groups you are in or own, each with how many people are in it.
Click that number, or **Manage…** on a group you own, to see who they are, its owners, and the spaces you are in that name it.

### Making a group

Every user except viewers can make a group, without waiting for an admin.

1. Click **New group** at the top of the Groups page and type a name (letters, digits and hyphens).
2. Pick the other people: matching users are offered as you type.
3. Click **Make the group**.

You are in the group and own it, so you say who else is in it.
The group is in no space until a space's member list names it.

### Owning a group

An owner sees **Manage…** beside the group, with **People** and **Owners**.
Change them and click **Save**.

- Taking someone out asks first ("Yes, take out bob"): they leave the spaces they were in only through the group, at once.
- A group always keeps an owner: to step down, name another owner first.
- An owner doesn't have to be in the group.
- If the group changed after you opened the page, Zonewiki saves nothing, says so and shows the group as it is now: make your change again.

### Leaving a group

Click **Leave…** beside a group, then **Leave dev**.
You leave the spaces you were in only through it, at once; its owners can put you back.

**Leave…** isn't offered for a group you own (take yourself out under **Manage…**), for one without owners (an admin's), or for one you are in only through another group.

### Renaming a group

Under **Manage…**, change **Name** and click **Rename**.
Every space that names the group names the new name instead, so its people stay where they were.

### Ending a group

**Remove** at the foot of **Manage…** ends a group, and takes it off every space's member list.
The spaces' pages stay where they are, for their other members; a space the group alone owned is left without an owner.
Only an admin can remove a group that is part of another group.

### Groups made of groups

When two teams share something, an admin can make a larger group out of them instead of naming everyone twice.
Click **New group** on the Groups page and, under **A group of groups**, type a name (say `product`) and the groups it includes (`dev`, `design`), and click **Make a group of groups**.
Whoever is in `dev` or `design` is then in `product` too, including anyone who joins a team later.

An admin changes what a group includes with **Everyone in** under its **Manage…**.
Taking a group out takes its people out of the spaces they were in only through the larger group.

## Moving a page to more or fewer readers

Because the folder decides who sees a page, moving a page is how you share it, or show it to fewer people from then on.
You can move a page if you write both where it is and where it goes.

1. Choose **Move to space…** in the page's ⋯ menu (on a private page that can only go to the main space: **Make shared…**).
2. Pick a place; each says who will see the page and who no longer will.
3. Click **Move**.

When a page goes to another space, the files it shows are copied along, and its links to them keep working.
Links to the page follow wherever all their readers see the new place: in the space it goes to, and on your and its members' private pages and tasks.
Other links, also in the space it left, keep the old name and lead nowhere, so nobody there learns where it went.
The page's own links to pages that not everyone in the new place sees become plain text or lead to no page; Zonewiki lists them before it moves anything.

Renaming a page into another place works the same way, and asks **Yes, move it**.
So do **Move to wiki** for a note and **Move folder…** on a folder's page list, which moves all the folder's pages at once.

> [!WARNING]
> A move doesn't take back what others could already see.
> People left out keep the page's versions up to the move, and find it in **Deleted Pages** ([Deleted pages](history.md#deleted-pages)).
> The original files stay in the old space, and its people can still open them.

The full rules: [Who may move a page to another space](../spec/users.md#who-may-move-a-page-to-another-space).

## Share links

A **share link** is an address that shows one page, or the pages of one folder, to anyone who has it, without an account.
Each link ends by itself after 90 days at most.
You have share links only if whoever runs your wiki turned them on ([Share links for strangers](self-hosting.md#share-links-for-strangers)).

### Making a share link

You can make one for any page or folder in a space you write in, the main space too.

1. Choose **Share link…** in the page's ⋯ menu.
   For a folder, click it in the breadcrumb and choose **Share link…** above its list of pages.
2. Under **The link works for**, choose 7, 30 or 90 days.
3. Click **Make the link**.
4. Click **Copy** and send the address to whom it is for.

The address is shown only this once, and Zonewiki can't show it again.
If you lose it, revoke the link and make another.
**Share link…** isn't there while [Sharing mode](navigation.md#sharing-mode) is on.

- **A page's link** shows that page alone.
- **A folder's link** shows every page in the folder and its subfolders, also those added later.
  It opens the folder's `index` page, if there is one, with a list of the other pages below it.
- Strangers see a page as it is now: each change you save shows at once, also while you are still editing.
- Private pages, guides and pages [not for sharing](navigation.md#pages-not-for-sharing) can't be shared, and neither can a whole space: share a folder in it.
- A space has at most 50 open links, and you can make 10 in an hour.

> [!WARNING]
> Whoever gets hold of the address reads the page, not only the person you sent it to.
> It stays in their browser's history and in the mail or chat you sent it with, and a company's or provider's proxy may keep it in its log.
> Share only what may be passed on, for as short a time as will do.

### What strangers see

They see the title, the summary, the text and the sources, with the pictures and files the page shows, and nothing of the wiki around it.

| On the page | What strangers see |
|---|---|
| A link to a page that the share link shows too | a link that opens it |
| A `[[link]]` to any other page | "(another page)", whether that page exists or not, also where you gave the link words of its own |
| A Markdown link `[words](address)` to any other page | the words alone, or "(another page)" where they only repeat the page's name |
| A task or a task list embedded in the page | "(a task)" |
| A checklist written in the page | its lines and ticks, but not when or by whom they were ticked |
| A picture or file the page shows | the file, exactly as it was uploaded, with its name |
| A picture kept in another space | "(an image)" |
| Tags, history, comments, backlinks, who wrote it | nothing |
| The names of the space and of the folders above | nothing; a shared folder's own subfolders are named |

What you typed yourself stays: a colleague's name, an `@mention`, a `#tag` in the text, the words of a Markdown link, anything in code.
So read the page once with a stranger's eyes before you send the link.

> [!WARNING]
> Zonewiki doesn't clean files: a photo may say where it was taken, and a PDF who wrote it.

### When a share link ends

A share link stops working

- on the day it says, at the time of day it was made;
- when someone revokes it;
- when the person who made it can no longer write in the space: they left it, only read there now, or their account was disabled or removed;
- when the person who made it sets a new password through a [reset link](#reset-links), or changes it while one for them is open;
- when the space is archived or closed;
- when the page or folder is deleted, or moved to another space;
- when a shared folder has no page left, or is moved into a folder that already has pages;
- when whoever runs the wiki turns share links off.

It stays ended, also when the page is restored, the space is unarchived or the person may write again: make a new one.
A page or folder renamed within its space keeps its link.
A page moved out of a shared folder is no longer shown by the folder's link.
Anyone who opens an ended link sees "This link doesn't work", without the reason.

### Seeing and revoking share links

Above its title, a shared page tells everyone in the space, such as **Shared by link until 30 January, by anna**.
**Share link…** lists the links that show the page or folder.
**Revoke** beside one asks first, then ends it at once; what someone has already read or saved stays with them.
You can revoke the links you made, a space's owners all of its links, and an admin every link.

On **Settings › Spaces**, **Manage…** lists all links of a space you own: what each shows, who made it and until when.
It also lists links that open nothing just now and says why, such as a page tagged `#noshare`.
Links you made to such a page are also in the page's own **Share link…**, so you can revoke them there without owning the space.
An admin sees the list of every space; in one they aren't in, it says who made a link and when it ends, but not what it shows.
The space's latest changes there say who made or revoked a link, but not for which page.

When you move a page or file a note to where a share link shows it, Zonewiki asks first.
When you import pages into a shared folder or restore one there, it says that strangers will read them.

The full rules: [Share links](../spec/security.md#share-links).

## For admins

### The Admin page

**Admin** in the user menu opens the Admin page, which only admins see.
Its **Users** tab lists every user with their role and groups.
**Disabled** or **Waiting for approval** in a row means they can't sign in.

**Manage…** in a row opens the rest: whether they have an assistant token (MCP), and what you can change:

- choose their **Role** and click **Save**;
- set their **Groups** (only groups there are; new groups are made under **Settings › Groups**) and click **Save**;
- where the wiki sends mail, set their **Mail address** and click **Save** ([Mail addresses](#mail-addresses));
- **Disable** them, **Reset password**, or **Remove…** them.

**Enable** for a disabled user and **Approve** for someone who signed up are in the row itself.

You can't disable or remove yourself here; another admin can.
You can change your own role, as long as another admin remains: a wiki always keeps one admin.

### The wiki's timezone

The Admin page's **Wiki** tab has the wiki's **Timezone**.
It decides when the wiki's day begins for everyone: what counts as due today in a mail or an assistant's answer, the times in a page's history, and when the morning mail goes out (from 7:00).

Type a name such as `Europe/Vienna` or pick one from the list, or click **Use this browser's** to take the one you are in, then **Save**.
Save the field empty to go back to the server's time.
The full rules: [The wiki's timezone](../spec/users.md#the-wikis-timezone).

### Listed spaces

The **Wiki** tab also has **Owners may list a space**, on unless you turn it off.
Turned off, no space is shown to anyone outside it, and **Manage…** no longer offers **Listed**.
Turned on again, the spaces listed before are listed again.

### Usage

**Settings › Usage**, for admins, shows how much the wiki is used over the last 7 days, 30 days and 8 weeks:
people active, sign-ins, pages shown, searches, changes to pages and tasks, and what assistants changed and called.
**Last active** lists the last day each user used the wiki, themselves or through their assistant; **By day** has the counts per day.

Zonewiki counts how many, never what: no page, task or search words are kept, and of a user only the day.
Whoever runs the server can read the numbers (not the names).
The full rules: [What is counted](../spec/users.md#what-is-counted).

### Adding users

Add people with an invite link, or let them sign up themselves.
There is no field for typing someone else's password: you never know it.

### Invite links

On the Admin page's **Users** tab, click **Invite user**, type a user name, pick a role, and click **Make an invite link**.
Copy the link and send it any way you like: Zonewiki doesn't mail it, and shows it only once.
A link made while you have Zonewiki open at `localhost` works on that computer only, and a line beside it says so.
To send one to someone else, [open Zonewiki to other devices](self-hosting.md#reaching-it-from-other-devices) first, then make it at the address they use.
If the line is there although you did, set `base-url` to that address ([The settings people change most](self-hosting.md#the-settings-people-change-most)), and make the link again.

The link works once, within 7 days.
It opens a page that asks for a password twice; **Join** makes the account and signs them in.

Open links are listed under **Open links**, with **Revoke** to take one back.
A new link for the same name replaces the old one.
A link stops working for good when the admin who made it is disabled, removed or no longer an admin.

While nobody is in the main space, a new user sees only their own pages and the spaces that take them in, and a viewer only those spaces.
To share with them, put them in a space or [add the main space](#adding-the-main-space).
The Users tab says so.

### Sign-up

Sign-up lets people ask for an account with their mail address.
Whoever runs the server turns it on and sets up mail ([Running Zonewiki yourself](self-hosting.md)).
When it's on, the login page links to it and the Users tab says so.

They type their address and click **Send the link**; the mail's link, valid 24 hours, asks for a user name and password (**Make my account**).
Three settings shape it:

- `signup-domains` takes only addresses at your domains;
- `signup-role` makes new accounts `viewer` (the default) or `editor`;
- `signup-approval = yes` holds each account until you click **Approve** on the Users tab.

Without `signup-domains` and `signup-approval`, anyone with a mail address can make an account.
A new account that needs no approval reads every space that names `everyone` at once, and at first the main space is one.

To turn someone down, remove them.

### Reset links

Click **Reset password** under a user's **Manage…**, **Copy** the link and send it to them; it works once, within 24 hours.
As with an invite, a link made at `localhost` works on that computer only ([Invite links](#invite-links)).
Setting a new password with it signs them out everywhere, and ends their assistants' connections and the share links they made.
If their password changes in the meantime, the link stops working.

> [!WARNING]
> A reset doesn't end an assistant's [token](assistants.md#a-token-for-any-client): whoever has it can still act as that user.
> If someone else may have it, the user must revoke it on the **Assistant** tab of **Settings**.

> [!NOTE]
> A reset link sets the password for whoever opens it, you included.
> So an admin could take over an account, but not unnoticed: the user's old password stops working.

### Disabling and removing users

**Disable**, under a user's **Manage…**, stops someone signing in and stops their assistant's token; their pages and tasks stay as they are.
**Enable** undoes it.

**Remove…** asks first, then removes the account.
Their private pages, notes and tasks stay in `~/<name>/`, seen by no one; someone added again under that name gets them back, with the drafts they left.
An admin can [delete them for good](#deleting-a-space-for-good).

Tasks in the main space still assigned to a disabled user or a viewer show in their row as "2 open tasks in the main space to hand on", linked to the list where you select them and **Assign…** them to someone else.
Before you remove a user, the **Remove…** dialog says the same of theirs.
Tasks in other spaces aren't counted, nor the main space's if you aren't in it, so a user without this line may still have some.

### A shared account

For a demo, or a screen in the office, several people sign in to one account with one password.
They all see its private pages, notes and tasks: a lock there means everyone who signs in to it.
Mark it with `./run.sh user shared NAME`, so that none of them changes its login and locks the others out:
the **Password** tab is gone from its **Settings**, and **Connect an assistant** offers no token to make or revoke.
You set its password and token with `./run.sh user passwd NAME` and `./run.sh user token NAME`.
One of them can still leave a group or a space with **Leave…**: that takes the account out for everyone who uses it, until an owner puts it back.

A shared account can be an editor or a viewer, never an admin, and the **Users** tab marks it **shared**.
`./run.sh user shared NAME --remove` makes it one person's account again.
The full rules: [Shared accounts](../spec/users.md#shared-accounts).

### Mail addresses

Users set their own mail address ([Your mail address](#your-mail-address)), and where the wiki sends mail you can set one for them under **Manage…**.
Zonewiki mails that address a link; no other mail goes there until its owner confirms, and until then the row says **address not confirmed yet**.
An address from sign-up or `./run.sh user email` counts as confirmed.

### Who changes guides

Only admins change the wiki's guide, and only a space's owners change its guides ([Who may change guides](wiki-guide.md#who-may-change-guides)).
You edit the wiki's guide from **Admin › Wiki**, and the guide of a space you own, other than the main space, under **Manage…** on **Spaces**.
What an assistant proposes for a guide waits until one of them [confirms it](wiki-guide.md#when-an-assistant-changes-a-guide).

### Commands for self-hosting admins

If you run Zonewiki yourself, you can also manage users, groups and spaces from the server's command line: [The commands an admin uses](self-hosting.md#the-commands-an-admin-uses).

## A public wiki

A wiki can also be shown to people who aren't signed in, called **visitors**.
Whoever runs the server sets this where Zonewiki is started ([Where settings live](self-hosting.md#where-settings-live)), not an admin in the browser:

| `ZONE_PUBLIC` | Visitors can |
|---------------|--------------|
| unset or `off` | nothing: everyone signs in (the default) |
| `view` | read the shared pages, search them and see their history |
| `edit` | also edit pages, make new ones and tick checkboxes |

Visitors see only the main space, and only while `everyone` is in it (else just the sign-in page): never tasks, notes, private pages or the pages of other spaces.
They can't upload, rename, delete or change a guide.
Their edits are saved as "anonymous".
A **Sign in** button lets users sign in as usual.

> [!WARNING]
> Everything shared is public then, with its whole history, and so is every uploaded file in the shared `_assets/` folder for whoever knows its name.
> Keep what isn't for everyone in private folders or spaces.
> A wiki strangers can edit should have a rate limit in the reverse proxy in front of it.
