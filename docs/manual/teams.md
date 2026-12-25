# Teams

Zonewiki works for one person, and just as well for a team sharing one wiki.
This page explains how several people use one wiki: signing in, private pages, spaces, groups and roles.
The second half is for admins: adding people, invite links, sign-up and a public wiki.

## Users

Each person who uses a wiki is a **user**, with their own user name and password.

- Their changes are saved in their name, so a page's history says who wrote what.
- An AI assistant they connect acts as them, and sees only what they see ([AI assistants](assistants.md)).
- They get private pages, notes and tasks that no one else sees (a viewer has none: [Roles](#roles)).

An admin adds the users ([For admins](#for-admins)).
A new wiki first asks for its first user's name and password: that user becomes the admin.

## Signing in

Open the wiki, type your user name or confirmed mail address and your **Password**, and click **Sign in**.

Once signed in, the round button with your initial, at the foot of the sidebar (on a phone at the top right), opens your [user menu](navigation.md#the-user-menu).
Its **Settings** has the tabs **Assistant**, **Password**, **Notifications** (where the wiki sends mail), **Appearance**, **Groups** and **Spaces** (and **Usage** for admins).

### Notifications

Zonewiki mails you only what you ask for, and only at an address you confirmed.
If your Settings has no **Notifications** tab, the wiki sends no mail: ask whoever runs the server ([Mail](self-hosting.md#mail)).

Open **Settings**, then the **Notifications** tab, tick what you want under **Mail me when**, and click **Save**:

- **Mentions**: someone mentions you (@name) on a page or in a task ([Mentioning someone](writing.md#mentioning-someone)), or wants you to see a page ([Telling someone about a page](writing.md#telling-someone-about-a-page)).
- **Tasks**: a task is given to you, or someone comments on a task you have, gave or follow ([News about your tasks](tasks.md#news-about-your-tasks)).
- **Each morning**: one mail with what is new on your tasks, the pages that mention you, the [pages you watch](history.md#watching-pages) that changed, and what is due today.
  A morning with nothing new sends nothing.

All are off until you tick them.
Every mail's last line leads back to this tab, where you turn it off.

### Your mail address

Your address is at the top of the **Notifications** tab.

1. Type your address and your password, and click **Save and send the link** (to change an address, click **Change…** first).
2. Open the link in the mail Zonewiki sent you, signed in as yourself, and click **Confirm**.
   The link works for a day; **Send the link again** sends a new one.

A new address replaces the old one at once, and waits for its own confirmation.
**Remove my address**, under **Change…**, stops all mail.

Some wikis, hosted ones mostly, require a confirmed address: until you have one, they open this tab with "Confirm your mail address to go on".
The full rules: [Mail addresses](../spec/users.md#mail-addresses).

### Changing your password

Open **Settings**, then the **Password** tab.
Type **Your password now**, then the new one twice (at least 8 characters), and click **Change password**.
You are signed out everywhere else, so this also ends a session someone else got hold of.
Assistants you connected stay connected, unless a [reset link](#reset-links) for you was open; end those on the **Assistant** tab of **Settings**.

Forgot your password?
Where the wiki sends mail, click **Forgot your password?** under the sign-in form and type your user name or mail address.
Zonewiki mails a link to your confirmed address; it sets a new password once, within 24 hours.
Otherwise, ask an admin for a [reset link](#reset-links).
Setting a new password with either link disconnects the assistants you connected.
An assistant's token keeps working: revoke it on the **Assistant** tab.

An account several people share has no **Password** tab ([A shared account](#a-shared-account)).

## Where a page lives decides who sees it

In Zonewiki the folder a page is in is the only thing that decides who sees it.
Not its tags, not its links, not its name.

| Where | Who sees and changes it | Mark |
|-------|-------------------------|------|
| `~/<you>/home/` | only you | a lock |
| `~/<you>/<name>/`, a private space of yours | only you | a lock and its title |
| `<name>/` | the people on the space's member list | two people and its title |
| `main/` | whoever is in the main space: at first everyone ([The main space](#the-main-space)) | none while everyone is in it, else two people and its title |

To anyone who may not see a page, it isn't there: it's left out of search, lists, backlinks and history, and opening its address says "There is no such page, or you can't see it.", the same as for a page that never was.
A link to it shows as plain words.
The line above a page's title says who reads and who writes it, after a lock or two people; click a space's to open its home.
The lock always means only you: a space of yours that others could join shows two people even while you are its only member.

> [!WARNING]
> Private means hidden inside Zonewiki, from other users and their assistants.
> It is not encrypted: whoever has the wiki's folder or its git repository on the server can read everything.

### Your private pages

**Private** in the sidebar (or `g p`) opens your private home, a page only you see.
**Private**, after a lock, at the start of a private page's breadcrumb lists all your private pages ([A folder's pages](navigation.md#a-folders-pages)).

To make a private page:

- Write a link on your private home or another private page, and click it: the new page is made in your private folder.
- Link to it by its path from any page, for example `[[/~/anna/home/diary]]`.
- File a note into your private folder ([Notes](notes.md)).

How links between private and shared pages work: [Links between private and shared pages](pages.md#links-between-private-and-shared-pages).
You may link to a private page from a shared page: you see a lock after the link, everyone else sees plain text.

**Notes are always private** until you move them to the wiki.
Files you upload to a private page are private too.

### A space's pages

A folder `<name>/` is a space: only the people on its member list see and change it ([Spaces](#spaces)).
The space you are in has a line in the sidebar (`g g`) that opens its home page; with several, the ones you opened last have a line each, and **All your spaces** opens a menu of them all.

- To make a page in a space, link to it from one of the space's pages and click the link ([Links between private and shared pages](pages.md#links-between-private-and-shared-pages)).
- A space's pages say, after two people, the space's title and who sees them above their title, such as **Dev team: anna and bo see this page.** With more than three people it says how many (**Dev team: 8 people see this page.**); hold the pointer over it for their names.
  Files you upload to them stay in the space.
- The space's title at the start of the breadcrumb lists its pages, with **New page here** and, on a folder, **Move folder…** ([Moving a page to more or fewer readers](#moving-a-page-to-more-or-fewer-readers)).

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

A viewer sees no Edit button, no Private or Notes, and no New task.
A viewer can still watch pages and get mail about them and about mentions (**Settings › Notifications**).
Someone who needs notes or tasks of their own should be an editor.

An admin is not a superuser:

- No one, not even an admin, sees another user's private pages, notes or tasks, or the pages of a space they aren't in.
- An admin manages every space without being in it; to read one, they must add themselves to its member list, which its members see.
- An admin owns a space only where its member list names them or `admins`.

## Spaces

A **space** is a folder `<name>/` with a member list: whoever is on it sees everything in it (pages, files, lists and history), and no one else does.
**Settings › Spaces** lists the spaces you are in, the main space first, each with how many people are in it and your role.
To see who they are, click **Manage…** beside a space you own, or the number of people in any other.

### Making a space

1. Click **New space** and choose who it is for: **With others** (the default) or **Only me** (a private space, below).
   The choice is for good: a private space never gets members, and a space with others never becomes a private one.
2. Give it a name (letters, digits and hyphens; capitals become lowercase) and, if you like, a title.
   A few names, such as `main` or `home`, are Zonewiki's own; it says so when you try one.
3. Add who else is in it: type a user, a group (`@family`), `everyone` or `admins`, choose whether they read, write or own, and click **Add**.
   Matching names are offered as you type.
   With nobody added you are in it alone so far, but an admin sees that it exists and can add people; for something private, choose **Only me**.
4. Click **Make the space**.

You own the new space, and Zonewiki opens its home page.
While the space has no other pages, its home offers **Import pages**, to bring notes from Obsidian, a DokuWiki or Markdown files into it ([Importing notes](importing.md)).
The name is the space's address for good, and can't be reused, even after the space is removed.
The title can change.

### Private spaces

A private space is a space of your own beside your private home, such as a journal or a job search.
Only you see it, nobody can be added to it, and an admin has no way into it.

- To make one, click **New space**, choose **Only me**, give it a name and a title, and click **Make the space**.
  Its home page is `~/<you>/<name>/index`.
- A folder of that name in your Private stays there, with its pages; to bring them into the space, move the folder (**Move folder…**).
- It has task lists of its own, seen by you alone; on its pages `[[tasks: list=todo]]` means the space's own list `todo`.
- It has a line in the sidebar, under **Private spaces**.
- Viewers have no private spaces.

**Settings › Spaces** lists your private spaces under **Only you**, each with **Manage…** to change its title or **Close…** it.
Close asks first, then keeps everything in the space but shows it to nobody, you included.
It is listed under **Closed** on the same page: **Reopen…** brings it back as it was, to you alone, and **Delete for good…** [erases it](#deleting-a-space-for-good).
An admin sees the name of a closed private space and that it is yours, never what is in it, and can reopen it for you or delete it for good.
The full rules: [Private spaces](../spec/spaces.md#what-a-private-space-is).

#### Sharing something private

A private space is private for good: nobody can ever be added to it.
To share something from it, move it into a space with others:

- **Pages:** click the space in the breadcrumb of one of its pages, then **Move folder…** ([Moving a page into a folder](pages.md#moving-a-page-into-a-folder)).
  **Manage…** on **Settings › Spaces** leads there too. For a single page, use **Move to space…** in its ⋯ menu.
- **A task list:** choose **Make shared…** in its ⋯ menu ([Lists](tasks.md#lists)).

Zonewiki says who will see it before anything moves.

### Managing a space

If you own a space, **Manage…** beside it changes its **Members** and its **Title**.

- Each member is a user, a group (`@dev`), `everyone` or `admins`, with a role: reads, writes or owns (`everyone` never owns).
  - `everyone` is every user of the wiki, also those who join later.
    In the main space of a [public wiki](#a-public-wiki) it lets in visitors too.
  - `admins` is whoever is an admin, now or later.
  - `@dev` is whoever is in the group, now or later ([Groups](#groups)).
- **×** takes a member out; the box below adds one.
- Someone named twice gets the larger role: read by name and write through a group means they write.
- Changing who is in, or who only reads, asks first, naming whom it affects; click **Yes, do it**.
- A space always keeps an owner: name another before you take out the last one.
- To have a space to yourself again, take the others out.
  Moving its pages into a private space [leaves old versions and files](#moving-a-page-to-more-or-fewer-readers) with the others.
- Everyone in the space sees its latest member changes, under **Manage…** or the number of people: when, by whom, and what changed.
  So an admin who adds themselves is seen.

Admins manage every space, even ones they aren't in, without seeing its pages.

People who only read a space see all of it and change nothing:
no Edit, Rename…, Delete… or Restore on its pages, no **New** in its lists and no box to tick on its tasks.
They can still watch its pages, follow and pin its lists, be mentioned, and leave the space.

### Listing a space

A space is hidden from everyone outside it, even its name.
So that people can find a space on a topic instead of making a second one, its owners can list it:

To list it, tick **Listed** under **Manage…** and click **Save**.
Every user then sees its title, name and owners under **Listed spaces** on **Settings › Spaces**, and nothing else of it.

To join a listed space, click **Ask to join** in its row.
Its owners get a note on **Updates** (and a mail, if they turned on mail for mentions), and an owner who agrees adds you under **Manage…**.

You can ask once a day, and again once its members change.
An admin can turn listing off for the whole wiki (on the **Wiki** tab of the Admin page).

### Leaving a space

If the member list names you, **Leave…** takes you out, unless you are its last owner.
If you are in a space only through a group, `everyone` or `admins`, leave that instead, or ask its owners.

### Archiving a space

**Archive** under **Manage…** keeps a finished space for reading: nobody changes anything in it, not even its owners.

- Its members still read and search its pages, which say they are archived.
- It moves from the **Spaces** menu to **Archived** on **Settings › Spaces**, and isn't listed.
- Its owners can still change its members and title, and **Unarchive** it, which gives everyone their role back.

### Closing a space

**Close…** under **Manage…** puts a space away: everything in it is kept, but nobody can open it, its members and owners included.
To keep it readable for its members, [archive it](#archiving-a-space) instead.

Zonewiki asks first, naming who loses sight of the space, and its task lists and open tasks.
After that:

- Its pages, files, task lists and history are as they were, and open to nobody.
- Its owners and the admins find it under **Closed** on **Settings › Spaces**; to everyone else it isn't there.
- Its name stays taken.
- An owner or an admin can [reopen it](#reopening-a-space) or [delete it for good](#deleting-a-space-for-good).

The full rules: [A space closed](../spec/spaces.md#a-space-closed).

### Reopening a space

An owner of a closed space, or an admin, finds **Reopen…** beside it under **Closed**.
Zonewiki asks first, naming who will see it again; then it is there as it was, with its members, pages, lists and files.
If an older version of Zonewiki deleted its pages when the space ended, restore the ones you want from its **Deleted Pages**.
An assistant connection limited to the space before doesn't get it back: change the connection.
A space marked **closed for good** can't be reopened by anyone, only deleted.

### Deleting a space for good

A closed space can be erased, with its pages, files, tasks and their whole history.
This can't be undone, not even by an admin.

1. [Close the space](#closing-a-space) if it is still open.
2. On **Settings › Spaces**, under **Closed**, click **Delete for good…** beside it.
3. Read what goes and what stays, type the space's name and click **Delete for good**.

The owner of a space can do this, and an admin.
Backups, exports and clones made before still hold the space, and pages and tasks moved out of it stay where they are now.
Pages and tasks elsewhere that show a file kept in it lose that file.
Pages and tasks moved into it from another space keep their older versions in that space's history, and the files those pages show stay there too.
The name of a space with others stays taken; the name of a private space is free for you again.

After a user is removed, an admin finds their private spaces and their home (their personal space) under **Closed** too, each by its name and whose it was, never what is in it.
Until they are deleted, a user added again under the same name gets them back.

The full rules: [A space deleted for good](../spec/spaces.md#a-space-deleted-for-good).

### The main space

Everything in `main/` is the **main space**, called Wiki unless its owners give it another title.
At first everyone is in it (`everyone`) and the admins own it (`admins:owns`), so every user reads the shared pages.
Its owners change its member list with **Manage…** on **Settings › Spaces**, like any space's.

Taking `everyone` out narrows it, and Zonewiki asks first, naming who loses it.
People outside the main space don't see its pages, lists, history or uploads.
They still read the wiki's guide and the pages it pulls in ([Who may change guides](wiki-guide.md#who-may-change-guides)).
For them the wiki opens on their private home.
The main space can't be removed, and its last owner can't leave it.

## Groups

A **group** is a set of users with a name, such as `dev` or `q3-plan`, and nothing else: it has no folder, pages or lists of its own.
A space's member list can name a group (`@dev`), and then whoever is in the group is in that space, as people come and go.
So whoever changes the group, its owners or an admin, also decides who gets into the space.
A group can also be made of other groups.

### Seeing your groups

**Settings** in the user menu, then the **Groups** tab, opens the Groups page.
It lists the groups you are in or own, each with how many people are in it.
Click that number, or **Manage…** on a group you own, to see who they are, its owners, and the spaces you are in that name it.

### Making a group

Every user except viewers can make a group, without waiting for an admin.

1. Click **New group** at the top of the Groups page and type a name: letters, digits and hyphens, at most 40; capitals become lowercase.
   `private`, `main`, `everyone`, `admins` and `shared` are taken.
2. Pick the other people: matching users are offered as you type.
3. Click **Make the group**.

You are in the group and own it, so you say who else is in it.
The group is in no space until a space's member list names it.
Two groups can't have the same name.

### Owning a group

An owner sees **Manage…** beside the group, with **People** and **Owners**.
Change them and click **Save**.

- Taking someone out asks first ("Yes, take out bob"): they leave the spaces they were in only through the group, at once.
- A group always keeps an owner: to step down, name another owner first.
- An owner doesn't have to be in the group.

### Leaving a group

Click **Leave…** beside a group, then **Leave dev**.
You leave the spaces you were in only through it, at once; its owners can put you back.

**Leave…** isn't offered:

- for a group you own: take yourself out under **Manage…**;
- for a group without owners (an admin's);
- for a group you are in only through another group.

### Renaming a group

Under **Manage…**, change **Name** and click **Rename**.
Every space that names the group names the new name instead, so its people stay where they were.
Nothing moves.
The old name is free afterwards, and a group made with it later is in none of those spaces.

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

When a page goes to another space, the files it shows are copied along.
Its links to them, images too, keep working, also when you only move it to another folder.
Links to it follow wherever all their readers see the new place: in the space it goes to, and on your and its members' private pages and tasks.
Other links, also in the space it left, keep the old name and lead nowhere, so nobody there learns where it went.
The page's own links to pages that not everyone in the new place sees become plain text, their words without the link (a relative markdown link stays, leading to no page): Zonewiki lists them in its question before it moves anything.

Renaming a page into another place works the same way, and asks **Yes, move it**.
So do **Move to wiki** for a note and **Move folder…** on a folder's page list, which moves all the folder's pages at once.

> [!WARNING]
> A move doesn't take back what others could already see.
> People left out keep the page's versions up to the move, and find it in **Deleted Pages** ([Deleted pages](history.md#deleted-pages)).
> The original files stay in the old space, and its people can still open them.

The full rules: [Who may move a page to another space](../spec/users.md#who-may-move-a-page-to-another-space).

## For admins

### The Admin page

**Admin** in the user menu opens the Admin page, which only admins see.
Its **Users** tab lists every user with their role and groups.
**Disabled** or **Waiting for approval** in a row means they can't sign in.

**Manage…** in a row opens the rest: whether they have an assistant token (MCP), and what you can change:

- choose their **Role** and click **Save**;
- set their **Groups** (only groups there are; new groups are made under **Settings › Groups**) and click **Save**;
- where the wiki sends mail, set their **Mail address** and click **Save**: they get a link to confirm it, and no mail goes to it until they did;
- **Disable** them, **Reset password**, or **Remove…** them.

**Enable** for a disabled user and **Approve** for someone who signed up are in the row itself.

Nobody, not even an admin, sees another user's private pages or knows their password.
You can't disable or remove yourself here, so you can't lock yourself out; another admin can.
You can change your own role, as long as another admin remains: a wiki always keeps one admin.

### The wiki's timezone

The Admin page's **Wiki** tab has the wiki's **Timezone**.
It decides when the wiki's day begins for everyone: what counts as due today in a mail or an assistant's answer, the times in a page's history, and when the morning mail goes out (from 7:00).

Type a name such as `Europe/Vienna` or pick one from the list, or click **Use this browser's** to take the one you are in, then **Save**.
Such a name follows summer time by itself.
The page shows what time it is in the wiki, so you see at once whether it is right.
Save the field empty to go back to the server's time.
The full rules are in [The wiki's timezone](../spec/users.md#the-wikis-timezone).

### Listed spaces

The **Wiki** tab also has **Owners may list a space**, on unless you turn it off.
Turned off, no space is shown to anyone outside it, and **Manage…** no longer offers **Listed**.
Turned on again, the spaces listed before are listed again.

### Usage

**Settings › Usage**, for admins, shows how much the wiki is used over the last 7 days, 30 days and 8 weeks:
people active, sign-ins, pages shown, searches, changes to pages and tasks, and what assistants changed and called.
**Last active** lists the last day each user used the wiki, themselves or through their assistant; **By day** has the counts per day.

Zonewiki counts how many, never what: no page, task or search words are kept, and of a user only the day.
The counts go back 8 weeks and are kept in `.zone/usage/`, outside the wiki's history.
Whoever runs the server can read the numbers (not the names).
What each count means: [What is counted](../spec/users.md#what-is-counted).

### Adding users

Add people with an invite link, or let them sign up themselves.
There is no field for typing someone else's password: you never know it.

### Invite links

On the Admin page's **Users** tab, click **Invite user**, type a user name, pick a role, and click **Make an invite link**.
Copy the link and send it any way you like: Zonewiki doesn't mail it, and shows it only once.
A link made while you have Zonewiki open at `localhost` works on that computer only, and a line beside it says so.
To send one to someone else, [open Zonewiki to other devices](self-hosting.md#reaching-it-from-other-devices) first, then make it at the address they use.
If the line is there although you opened Zonewiki at that address, tell Zonewiki the address: set `base-url` ([The settings people change most](self-hosting.md#the-settings-people-change-most)), and make the link again.

The link works once, within 7 days.
It opens a page that greets them by name and asks for a password twice; **Join** makes the account and signs them in.
Opening the link alone changes nothing, so a mail scanner can't use it up.

Open links are listed under **Open links**, with **Revoke** to take one back.
A new link for the same name replaces the old one.
A link stops working when the admin who made it is no longer an admin (made an editor, disabled or removed), and stays ended if they become admin again: make a new one then.
An invite also ends if someone adds a user of that name in `.zone/config` by hand.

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
Setting a new password with it signs them out everywhere and ends their assistants' connections.
If their password changes in the meantime, the link stops working, and their assistants' connections end too.
Where the wiki sends mail, users with a confirmed address can get a link themselves (**Forgot your password?**); a mailed link replaces one you made.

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
Their private pages, notes and tasks stay in `~/<name>/`, seen by no one; someone added again under that name gets them back, with the drafts they left and the pages they watched.
An admin can [delete them for good](#deleting-a-space-for-good).
Their open invite or reset link goes too; if Zonewiki can't end it, the user isn't removed, and the page says why.

Tasks in the main space still assigned to a disabled user or a viewer show in their row as "2 open tasks in the main space to hand on", linked to the list where you select them and **Assign…** them to someone else.
Before you remove a user, the **Remove…** dialog says the same of theirs.
Tasks in other spaces aren't counted, as an admin may not see them, so a user without this line may still have some there; and if you aren't in the main space yourself, its tasks aren't counted for you either: ask someone who is.

### A shared account

For a demo, or a screen in the office, several people sign in to one account with one password.
They all see its private pages, notes and tasks: a lock there means everyone who signs in to it.
Mark it with `./run.sh user shared NAME`, so that none of them changes its login and locks the others out:
the **Password** tab is gone from its **Settings**, and **Connect an assistant** offers no token to make or revoke.
You set its password and token with `./run.sh user passwd NAME` and `./run.sh user token NAME`.
One of them can still leave a group or a space with **Leave…**: that takes the account out for everyone who uses it, until an owner puts it back.

Each assistant that signs in through the browser is still a connection of its own.
A shared account can be an editor or a viewer, never an admin, and the **Users** tab marks it **shared**.
`./run.sh user shared NAME --remove` makes it one person's account again.
The full rules: [Shared accounts](../spec/users.md#shared-accounts).

### Mail addresses

A user's mail address is used for task mails and to tell sign-ups apart.
Where the wiki sends mail, the **Users** tab has a field for it under each name: type the address and click **Save**.
Zonewiki mails that address a link; no other mail goes there until its owner confirms, and until then the row says **not confirmed yet**.
Users set their own the same way ([Your mail address](#your-mail-address)).
Sign-up records an address as confirmed, and so does `./run.sh user email`.
Without a confirmed address a user gets no mail.

### Who changes guides

Only admins change the wiki's guide, and only a space's owners change its guides ([Who may change guides](wiki-guide.md#who-may-change-guides)).

### Commands for self-hosting admins

If you run Zonewiki yourself, you can also manage users, groups and spaces from the server's command line: [The commands an admin uses](self-hosting.md#the-commands-an-admin-uses).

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
A **Sign in** button at the foot of the sidebar, on a phone at the top right, lets users sign in as usual.

> [!WARNING]
> Everything shared is public then, with its whole history, and so is every uploaded file in the shared `_assets/` folder for whoever knows its name.
> Keep what isn't for everyone in private folders or spaces.
> A wiki strangers can edit should have a rate limit in the reverse proxy in front of it.
