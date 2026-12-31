// A task app's list, drawn (tasks.js initTasksInstance): render() draws the
// shown tab's cards (Focus, Open in sections or as the Plan board,
// Closed by year) from app.st and wires them; notes and comments come
// rendered as pages are (htmlOf). What it uses of the app comes in app
// (its state in app.st).
import TasksCore from '../tasks-core.js';
import { renderFigures } from './figures.js';
import { openDatePicker } from './datepicker.js';
import { attrs, html, putHtml, trusted } from './html.js';
import { ICONS, named, placeLabel } from './icons.js';
import { commentCardHtml, commentStamp, importanceMark, subtaskCounts, dueDateClass, formatDate, linkifyTitle, people, plainTitle, shortDate, todayStr } from './taskutil.js';
import { highlightIn, noteKeys, plainHtml, renderedHtml, renderTexts, textKey, textOf } from './tasktexts.js';

const { sortBy } = TasksCore;

export function initTaskRender(app) {
const { st } = app;

// The HTML of a note or comment of task (renderedHtml, by textKey: a
// text renders from its task's space). One not rendered yet (a
// task another task list app or the MCP just changed) shows as plain text, is
// fetched, and the list and the modal's comments redrawn when it is here.
let missingTexts = null;
function htmlOf(kind, task, text) {
  const e = textOf(task, text);
  const html = renderedHtml[kind].get(textKey(e));
  if (html !== undefined) return html;
  if (!missingTexts) {
    missingTexts = { notes: [], comments: [] };
    queueMicrotask(async () => {
      const want = missingTexts;
      missingTexts = null;
      if (!await renderTexts(want)) return;
      render();
      // (Gone from the list by now, its form stays: a comment may be half written.)
      const shown = app.opening() && st.tasks.find(t => t.id === st.commentsTaskId);
      if (shown) app.renderComments(shown);
    });
  }
  missingTexts[kind].push(e);
  return plainHtml(text);
}

// The shown tab's tasks in its order. Open and Focus show the manual order
// as one list (ORDERED), Focus being Open filtered. A due task has no
// section of its own: it keeps its place in the order, and its date's
// colour marks it. Updates: the latest news first (of many, the top is what
// just happened), a read task where its news put it.
function inViewOrder(filtered) {
  let orderedTasks;
  if (st.activeView === 'updates') {
    const at = t => app.newsOf(t)?.at || '';
    orderedTasks = [...filtered].reverse().sort((a, b) => at(b).localeCompare(at(a)));
  } else if (st.activeView === 'open' && app.activeSort()) {
    orderedTasks = [...filtered].reverse().sort(sortBy(app.activeSort(), app.openOrder));
  } else if (app.ORDERED[st.activeView]) {
    // The view's manual order (app.openOrder: space by space, each in its
    // own), which the Plan board uses too. Reversed first,
    // so tasks created in the same second (created_at has no finer
    // resolution) keep newest-first.
    orderedTasks = [...filtered].reverse().sort(app.openOrder);
  } else {
    orderedTasks = app.sortTasks(filtered);
  }
  return orderedTasks;
}

// A day in an empty tab's words: "up to tomorrow", "from Sep 21".
const emptyDay = d => formatDate(d).replace(/^(Today|Tomorrow|Yesterday)$/, w => w.toLowerCase());

// What the view shows was read with some tasks left out, as they couldn't be
// read just now: the line above the list says so, and an empty view doesn't
// say that there is nothing. Closed lacks a year's button (yearsPart) where
// that year's file couldn't be read, though its own tasks are all there.
const lacksSome = () => !!(st.activeView === 'closed' ? st.closedPart || st.yearsPart : st.part);
const partEl = app.appEl.querySelector('.tasks-part');
const EMPTY_PART = 'No tasks in what could be read.';

// A tab with nothing to show says so, by the days a filter tab covers
// (TasksCore.tabEmptyWords); one of today alone offers the Plan board.
function renderEmpty() {
  if (st.selectedIds.size) app.clearSelection();
  const part = lacksSome();
  if (st.activeView === 'updates') {
    putHtml(app.listEl, html`<li class="tasks-empty">${part ? EMPTY_PART : 'No updates. A task someone gives you, a comment on one of yours or a mention shows here.'}</li>`);
  } else if (st.tab && st.activeView !== 'closed') {
    const days = app.shownDays();
    const plan = days.dated && days.to === todayStr();
    putHtml(app.listEl, html`<li class="tasks-empty">${part ? EMPTY_PART : `${TasksCore.tabEmptyWords(days, todayStr(), emptyDay)}.`}${plan
      ? html` <button type="button" class="btn btn-sm" data-goto-tab="plan">Plan your day</button>` : ''}</li>`);
    app.listEl.querySelector('[data-goto-tab]')?.addEventListener('click', () => { st.cut = 'day'; app.switchTab('plan'); });
  } else {
    putHtml(app.listEl, html`<li class="tasks-empty">${part ? EMPTY_PART : 'No tasks here.'}</li>`);
  }
}

// The list ref on a card: a link to it.
function listTag(ref) {
  const text = html`${app.listMembers(ref) ? html`${named('people', 'Shared')} ` : ''}${app.listLabel(ref)}`;
  return html`<a class="task-tag task-tag-list" href="/tasks?list=${encodeURIComponent(ref).replace(/%2F/g, '/')}" draggable="false" title="${app.listTooltip(ref)}">${text}</a>`;
}

// A task's card. draggable: it can be picked up (the tabs in the manual
// order); extraClass: more classes for its <li>; day: that of its section on
// the Plan board, whose heading says a start of that day already, and Today's
// that some are carried over.
function taskHTML(task, draggable = !!app.ORDERED[st.activeView], extraClass = '', day = '') {
  // A task ticked off here shows as it was, struck through (st.ticked), and
  // isn't picked up.
  const pending = st.ticked.has(task.id);
  // One the user only reads (app.writesTask) is neither picked up nor
  // ticked, and its dates and Skip don't open (task-reads, tasks.css).
  const reads = !app.writesTask(task);
  if (pending || reads) draggable = false;
  const closedClass = (task.closed_at ? 'task-closed' : '') + (task.wont_do ? ' task-wont-do' : '') +
    (pending ? ' task-completing' : '');
  const dueClass = dueDateClass(task);
  // The list the task is in, first and marked (icon, tint, tooltip), as in
  // the filter; not in a view of that one list, where every card would say it.
  // A link to the list (a tap follows it on the selected card only: tasks.js).
  const listRef = app.taskList(task);
  // nor By list, where its section does.
  const listChip = listRef && listRef !== app.initList && !(st.activeView === 'plan' && st.cut === 'list')
    ? listTag(listRef) : '';
  // A click on a tag filters the list by it (tasks.js), but not where the
  // list has no filter: Updates with few cards (js/updates.js: data-few).
  const filters = !!app.filterSearch && !app.appEl.closest('[data-few]');
  const tagList = (task.tags || []).map(t => filters
    ? html`<span class="task-tag task-tag-filter" data-tag="${t}" title="Filter by #${t}">#${t}</span>`
    : html`<span class="task-tag">#${t}</span>`);
  const tags = listChip || tagList.length ? html`${listChip}${tagList}` : '';
  const recIcon = task.recurrence ? html`<span class="task-recurring" title="Recurring">${named('repeats', 'Repeats')}</span>`
    : task.keep ? html`<span class="task-recurring task-keep" title="Keep: back to ${app.tabLabel('open')} when ticked off">${named('keep', 'Comes back when ticked off')}</span>` : '';
  // A keep task's last completion, e.g. when the milk was last bought.
  const lastDoneDisplay = task.keep && task.last_done && !task.closed_at
    ? html`<span class="task-last-done" title="Last done">${named('done', 'Last done')} ${shortDate(task.last_done)}</span>` : '';
  // Comments: a count; hovering shows the latest, a click opens them.
  const comments = task.comments || [];
  const lastComment = comments[comments.length - 1];
  const commentsDisplay = lastComment
    ? html`<button type="button" class="task-comments-btn" data-id="${task.id}" title="${commentStamp(lastComment) + ': ' + lastComment.text}" aria-label="${comments.length} comment${comments.length === 1 ? '' : 's'}">${ICONS.comments} ${comments.length}</button>` : '';
  const dueSign = named('due', dueClass === 'task-overdue' ? 'Overdue' : 'Due');
  const startSign = named('start', 'Start');
  const dueDisplay = !task.closed_at
    ? html`<span class="task-due task-clickable-date ${dueClass}${task.due_date ? '' : ' task-date-empty'}" data-id="${task.id}" data-field="due_date" title="${task.due_date ? 'Click to change due date' : 'Set due date'}">${dueSign}${task.due_date ? ' ' + formatDate(task.due_date) : ''}</span>`
    : (task.due_date ? html`<span class="task-due ${dueClass}">${dueSign} ${formatDate(task.due_date)}</span>` : '');
  // A past start date means "available since", not late — so it reads
  // "since Sep 21" with no warning styling.
  const startLabel = !task.start_date ? ''
    : (!task.closed_at && task.start_date < todayStr())
      ? `since ${shortDate(task.start_date)}` : formatDate(task.start_date);
  // Said by the section's heading: it shows under the pointer only.
  const startSaid = !task.start_date || task.start_date === day || (!!day && TasksCore.isCarried(task, todayStr()));
  const startDisplay = !task.closed_at
    ? html`<span class="task-date-info task-start-info task-clickable-date ${startSaid ? 'task-date-empty' : ''}" data-id="${task.id}" data-field="start_date" title="${task.start_date ? 'Click to change start date' : 'Set start date'}">${startSign}${startLabel ? ' ' + startLabel : ''}</span>`
    : (task.start_date ? html`<span class="task-date-info task-start-info">${startSign} ${formatDate(task.start_date)}</span>` : '');
  const closedDisplay = task.closed_at
    ? (task.wont_do
        ? html`<span class="task-date-info">${ICONS.wontDo} won't do</span>`
        : html`<span class="task-date-info" title="${task.closed_at.slice(0, 10)}">done: ${shortDate(task.closed_at.slice(0, 10))}</span>`)
    : '';

  // Marks that there are notes, which the line hides; open or not, so
  // expanding a line changes nothing on it.
  // A task with subtasks (checklist items in its notes) says how many are
  // done instead: "☑ 1/3".
  const subtasks = subtaskCounts(task.description);
  const subtasksLabel = `${subtasks.done} of ${subtasks.total} subtask${subtasks.total === 1 ? '' : 's'} done`;
  const notesDisplay = subtasks.total
    ? html`<button type="button" class="task-has-notes task-subtasks${subtasks.done === subtasks.total ? ' task-subtasks-done' : ''}" data-id="${task.id}" title="${subtasksLabel}" aria-label="${subtasksLabel}">${ICONS.tasks} ${subtasks.done}/${subtasks.total}</button>`
    : task.description?.trim()
    ? html`<button type="button" class="task-has-notes" data-id="${task.id}" title="Has a description" aria-label="Has a description">${ICONS.description}</button>` : '';
  const skipBtnHtml = (!task.closed_at && task.recurrence)
    ? html`<button class="task-skip-btn" data-id="${task.id}" title="Skip this occurrence (series continues)" aria-label="Skip this occurrence">${ICONS.skip}</button>`
    : '';
  // Who has it, after the tags or in a wide list's column (tasks.css, which
  // hides the @ there): your own name set apart, the name of someone who can
  // no longer be given tasks struck through.
  const assignee = task.assignee || '';
  const formerAssignee = TasksCore.assigneeGone(task, people);
  const leftList = formerAssignee && (!people.users.size || people.users.has(assignee));   // none of the list's members now
  // Out of the list's members they don't see it; else they no longer write
  // in its space, said as the dialog says it (js/taskfields.js).
  const unseen = leftList && people.members?.[task.list || '']?.includes(assignee.toLowerCase()) === false;
  // What the task has for you that you haven't seen (its news): a
  // task someone gave you is marked new, any other news says what it is.
  // In Updates a task read since keeps its mark, quiet (app.newsOf), and one
  // not read yet has Mark read: the news seen without opening the task.
  const news = app.newsOf(task);
  const unread = !!task.news;
  const NEWS = { comment: 'commented', mention: 'mentioned you', closed: 'closed it', reopened: 'reopened it', handed: 'gave it on', taken: 'took it', due: 'moved the date', described: 'changed it', added: 'added it', start: 'moved the start' };
  const readCls = news && !unread ? ' task-news-read' : '';
  // In Updates the card says it all on a line of its own: everything since
  // you last looked, the oldest first ("bob commented twice · anna closed
  // it"), when the latest was, and under it what the latest comment among
  // them says, so most news is read without opening the task. Plain text,
  // a line or two (the task's dialog has the comment as written).
  const inUpdates = st.activeView === 'updates';
  // Mark read on a card not read yet, Mark unread on one read (its look
  // taken back), at the end of the line that says what happened.
  const readBtn = inUpdates && news && app.appEl.dataset.writes === '1'
    ? html`<button type="button" class="task-read-btn" data-id="${task.id}" data-read="${unread ? '' : '1'}" title="${
      unread ? 'Mark as read, without opening it' : 'Mark as unread again'}">${unread ? 'Mark read' : 'Mark unread'}</button>` : '';
  const newsHtml = inUpdates && news
    ? html`<div class="task-news${readCls}"><span class="task-news-what">${news.said}</span><span class="task-news-when" title="${`${shortDate(news.at.slice(0, 10))} ${news.at.slice(11)}`}">${news.ago}</span>${readBtn}${
        news.comment ? html`<div class="task-news-comment" title="${`${news.comment_by}'s comment`}">${news.comment}</div>` : ''}</div>`
    : '';
  const newDisplay = !news || inUpdates ? ''
    : news.kind === 'given'
      ? html`<span class="task-new${readCls}" title="${`${news.by} gave you this task on ${shortDate(news.at.slice(0, 10))}`}">new</span>`
      : html`<span class="task-new task-update-mark${readCls}" title="${`${shortDate(news.at.slice(0, 10))} ${news.at.slice(11)}${unread ? ': open the task to mark it read' : ''}`}">${news.by} ${NEWS[news.kind]}</span>`;
  // By person the section says who has it (not of a former assignee, whose
  // task is under Unassigned).
  const sectionSays = st.activeView === 'plan' && st.cut === 'person' && !formerAssignee;
  // In My tasks a task is yours unless its card says otherwise: yours don't
  // say so, one no one has does (a list's unassigned tasks, where you show them).
  const saysNoOne = app.initMine && !assignee && !task.private;
  const assigneeDisplay = saysNoOne ? html`<span class="task-assignee task-assignee-none" title="No one has this task">Unassigned</span>`
    : !assignee || sectionSays || (app.initMine && assignee === people.me && !formerAssignee) ? ''
    : html`<span class="task-assignee${assignee === people.me ? ' task-assignee-me' : ''}${formerAssignee ? ' task-assignee-former' : ''}" title="${
        unseen ? `Assigned to ${assignee}, who doesn’t see this list anymore: it counts as no one’s`
          : leftList ? `${TasksCore.notWriterWhy(task.list || '', assignee, app.spaceTitleOf(task.list), people)}, whose list it is: the task counts as no one’s`
          : formerAssignee ? `Was assigned to ${assignee}, who can no longer be given tasks`
          : assignee === people.me ? 'Assigned to you' : `Assigned to ${assignee}`}"><span class="task-at">@</span>${assignee}</span>`;
  // What the task has, beside its title; its dates stand alone at the row's end.
  const tagsBox = tags && html`<span class="task-tags">${tags}</span>`;
  const signs = newDisplay || notesDisplay || commentsDisplay
    ? html`<span class="task-signs">${newDisplay}${notesDisplay}${commentsDisplay}</span>` : '';
  const tagsRight = tagsBox || signs ? html`<span class="task-tags-right">${tagsBox}${signs}</span>` : '';
  const privateDisplay = task.private
    ? html`<span class="task-private" title="Private: only you see it">${named('private', 'Private')}</span>` : '';
  const hasMeta = !task.closed_at || dueDisplay || startDisplay || closedDisplay || recIcon || privateDisplay || tagsRight || assigneeDisplay;
  // Nothing in it that a line of its own on a phone is for: at most the lock.
  const bare = !(tagsRight || assigneeDisplay || recIcon || closedDisplay || task.due_date || !startSaid);
  const metaHtml = hasMeta ? html`<div class="task-meta${bare ? ' task-meta--bare' : ''}">${tagsRight}${assigneeDisplay}<span class="task-meta-right">${skipBtnHtml}${privateDisplay}${recIcon}${lastDoneDisplay}${dueDisplay}${startDisplay}${closedDisplay}</span></div>` : '';
  // A card's details (its description, its latest comments) are in it, shown
  // when it is opened. Their HTML is the server's (htmlOf), and in a long
  // list it isn't fetched for every task up front (taskdata.js lazyTexts):
  // a card whose texts aren't rendered yet has their places empty and marked
  // (data-lazy, not shown), and opening its details fetches them and draws
  // the list again (taskview.js setExpanded), so no card shows plain text.
  const detailsShown = task.id === st.expandedId && st.detailsOpen;
  const latest = comments.slice(-3).reverse();
  const have = (kind, text) => renderedHtml[kind].has(textKey(textOf(task, text)));
  const descReady = !task.description || have('notes', task.description);
  const commentsReady = latest.every(c => have('comments', c.text));
  const lazy = ready => attrs({ 'data-lazy': !ready });
  // trusted(): the server's renderMd, then defuseHTML (POST /api/render-notes),
  // or plainHtml's escaped text while that is fetched (htmlOf).
  const descHtml = task.description
    ? html`<div class="task-desc page-content" data-rendered${lazy(descReady)}${attrs({ 'data-task-keys': noteKeys.get(textKey(textOf(task, task.description)))?.join(',') })}>${descReady || detailsShown ? trusted(htmlOf('notes', task, task.description)) : ''}</div>` : '';
  // The latest comments, newest first: shown only while the task's details
  // are open (the line has the 💬 count; the modal has them all).
  const earlier = comments.length - 3;
  const commentsHtml = comments.length
    ? html`<div class="task-card-comments"${lazy(commentsReady)}><div class="task-card-comments-label">Comments</div>${
        commentsReady || detailsShown ? latest.map(c => commentCardHtml(commentStamp(c), htmlOf('comments', task, c.text))) : ''}${
        earlier > 0 ? html`<button type="button" class="task-comments-more" data-id="${task.id}">${earlier} earlier…</button>` : ''}</div>`
    : '';
  // Lines with details get the expand button.
  const expandBtn = descHtml || commentsHtml
    ? html`<button type="button" class="task-expand-btn" data-id="${task.id}" aria-expanded="${String(detailsShown)}" aria-label="Description and comments" title="Description and comments (l / h)">${ICONS.expand}</button>` : '';
  return html`
    <li class="task-item ${closedClass}${reads ? ' task-reads' : ''} ${extraClass}${task.id === st.expandedId ? ' task-expanded' + (st.detailsOpen ? ' task-details' : '') : ''}" data-id="${task.id}"${attrs({ draggable: draggable ? 'true' : null, 'data-drag': draggable })}>
      <label class="task-checkbox">
        <input type="checkbox"${attrs({ checked: !!(task.closed_at || pending), disabled: reads })} data-id="${task.id}">
      </label>
      <div class="task-content" data-id="${task.id}">
        ${importanceMark(task)}<span class="task-title" data-id="${task.id}">${linkifyTitle(task.title, task.space)}</span>
      </div>
      <div class="task-actions">
        ${expandBtn}<button type="button" class="task-menu-btn" data-id="${task.id}" aria-label="More actions" aria-haspopup="menu" title="More actions">${ICONS.dots}</button>
      </div>
      ${metaHtml}${newsHtml}${descHtml}${commentsHtml}
    </li>`;
}

// A long section draws its first DRAW cards and a row that shows the rest
// (st.drawAll: the sections asked for whole; st.mustDraw: tasks that have to
// be seen, a link's, a new one, which their section then shows whole): All
// tasks of a large wiki is thousands of cards, and a list is read from its
// top. The filter still searches every task, and counts are of all.
const DRAW = 200;
function windowed(key, tasks, draw = DRAW) {
  if (tasks.length <= draw || st.drawAll.has(key) || tasks.slice(draw).some(t => st.mustDraw.has(t.id))) return [tasks, ''];
  return [tasks.slice(0, draw), html`<li class="tasks-show-more tasks-draw-more"><button type="button" class="btn" data-draw-more="${key}">Show ${tasks.length - draw} more</button></li>`];
}

// The Plan board: one section per day, whose dividers double as drop
// targets.
function planHTML(filtered) {
  const filtering = app.userFiltering();
  const today = todayStr();
  const sections = app.boardBuckets(filtered).map(s => {
    // A section with cards folds from its header (not while filtering:
    // a match must never hide in a folded section).
    const fid = app.foldId(s.key, today);
    const foldable = s.tasks.length && !filtering;
    const isFolded = foldable && st.folded.has(fid);
    const count = live(s.tasks).length;
    const over = app.LIMIT && s.date && count >= app.LIMIT;
    const overCls = over ? ' board-day--over' : '';
    const overIcon = over
      ? html`<span class="board-day-over-icon" title="Over the limit (${count}/${app.LIMIT})">${named('warning', 'Over the limit')}</span>`
      : '';
    const dropAttr = attrs(s.droppable
      ? { 'data-drop-bucket': s.key, 'data-drop-day': s.date || '', 'data-drop-person': s.person, 'data-drop-list': s.list, 'data-ordered': s.ordered ? '1' : null }
      : { 'data-ordered': s.ordered ? '1' : null });
    const emptyCls = (s.tasks.length ? '' : ' board-day--empty') + (isFolded ? ' board-day--folded' : '');
    // The deadlines on this day, wherever their cards sit, Unplanned's
    // overdue tasks and Today's carried-over ones (both shown
    // even folded): a click lists them (headerTasksMenu), the tooltip
    // names them.
    const listBtn = (list, which, title, cls = '') => list?.length
      ? html`<button type="button" class="board-day-due${cls}" data-header-tasks="${s.key}" data-header-list="${which}" title="${title + ': ' + list.map(t => plainTitle(t.title)).join(', ')}">${list.length} ${which}</button>`
      : '';
    const dueBtn = [listBtn(s.carried, 'carried', 'Carried over, on Today since an earlier day', ' board-day-carried'),
      listBtn(s.due, 'due', `Due ${s.label}`),
      listBtn(s.overdue, 'overdue', 'Overdue', ' board-day-overdue')];
    // The whole header folds the section (the label is its button, for
    // the keyboard and screen readers); only the due/overdue count does its own.
    const foldAttr = attrs({ 'data-fold': foldable ? fid : null });
    const label = foldable
      ? html`<button type="button" class="board-day-fold" data-fold="${fid}" aria-expanded="${String(!isFolded)}" title="${isFolded ? 'Show' : 'Hide'} these tasks">${placeLabel(s.sign, s.label)}</button>`
      : placeLabel(s.sign, s.label);
    const header = html`<li class="board-day-divider${overCls}${emptyCls}${foldable ? ' board-day--foldable' : ''}"${dropAttr}${foldAttr}><span class="board-day-label">${label}${dueBtn}</span>${overIcon}<span class="board-day-count">${count}</span></li>`;
    // An empty section is just its header row, which is itself the drop
    // target (styled tall enough to hit). Nothing grows when a drag
    // starts, so the section you aim at never moves under the pointer.
    // A section's tasks are its share of the manual order (where it is
    // `ordered`), placed among each other as on Open.
    const [shown, more] = isFolded ? [[], ''] : windowed('plan:' + s.key, s.tasks);
    const body = shown.map(t => taskHTML(t, true, 'board-item', s.date));
    return html`${header}${body}${more}`;
  });
  return html`${sections}`;
}

// Focus, Open and Closed: the list's HTML.
function listHTML(orderedTasks) {
  const out = [];
  let truncated = false;
  // A filter tab with a limit warns at it.
  if (st.tab?.limit && st.activeView === 'open') {
    const inFocus = live(orderedTasks).length;
    if (inFocus >= st.tab.limit) {
      out.push(html`<li class="today-limit-bar today-over-limit"><span>${ICONS.warning} ${inFocus} tasks in ${st.tab.name} (limit: ${st.tab.limit})</span></li>`);
    }
  }
  // No tab is highlighted in Closed, so the list says where you are.
  if (st.activeView === 'closed') {
    // Earlier years (the yearly archives) are one click away.
    const shown = st.closedYear || app.thisYear;
    const years = st.closedYears.includes(shown) ? st.closedYears : [...st.closedYears, shown].sort().reverse();
    const yearBtns = years.length > 1
      ? html`<span class="closed-years">${years.map(y =>
          html`<button type="button" data-closed-year="${y}" aria-pressed="${String(y === shown)}">${y}</button>`)}</span>`
      : '';
    out.push(html`<li class="task-inbox-divider task-inbox-divider--only">Closed${yearBtns}</li>`);
  }
  // The Closed view shows the page the server answered (js/taskdata.js
  // loadClosed), and says how many more there are.
  let displayTasks = orderedTasks;
  const moreClosed = st.activeView === 'closed' ? Math.max(0, (st.closedTotal || 0) - orderedTasks.length) : 0;
  if (st.activeView === 'closed' && moreClosed > 0 && st.closedLoaded) truncated = true;
  // Open sorted: by deadline the tasks with one, then those without, each
  // under a heading; newest first under one. Not drop targets: nothing
  // drags here.
  if (st.activeView === 'open' && app.activeSort()) {
    const heading = (label, tasks) => tasks.length
      ? html`<li class="plan-subdivider sort-heading"><span>${label}</span><span class="board-day-count">${live(tasks).length}</span></li>` : '';
    const group = (label, tasks) => {
      const [shown, more] = windowed('sort:' + label, tasks);
      return html`${heading(label, tasks)}${shown.map(t => taskHTML(t, false))}${more}`;
    };
    out.push(app.activeSort() === 'due'
      ? [group('By deadline', displayTasks.filter(t => t.due_date)), group('No deadline', displayTasks.filter(t => !t.due_date))]
      : group('Newest first', displayTasks));
    displayTasks = [];
  }
  // Open and Focus: the manual order, one list, a new task on top.
  else if (app.ORDERED[st.activeView]) {
    const [shown, more] = windowed(st.activeView + ':list', displayTasks);
    out.push(shown.map(t => taskHTML(t)), more);
    displayTasks = [];
  }
  // Updates: in no order of the user's, so nothing is dragged or ranked; a
  // task read since is muted (task-read).
  else if (st.activeView === 'updates') {
    const [shown, more] = windowed('updates', displayTasks);
    out.push(shown.map(t => taskHTML(t, false, 'task-update' + (t.news ? '' : ' task-read'))), more);
    displayTasks = [];
  }
  out.push(displayTasks.map(t => taskHTML(t)));
  if (truncated) {
    out.push(html`<li class="tasks-show-more"><button class="btn" id="tasks-show-more-btn">Show more (${moreClosed} remaining)</button></li>`);
  }
  return html`${out}`;
}

// What the cards of a fresh list answer to, and the selection carried over;
// `was`: where the selected card was before (selectedBox).
function wireListHandlers(was) {
  app.listEl.querySelectorAll('.task-menu-btn').forEach(btn => {
    btn.addEventListener('click', e => {
      e.stopPropagation();
      app.openTaskMenu(btn.dataset.id, btn);
    });
  });
  // 💬 toggles the line's details (the latest comments among them).
  app.listEl.querySelectorAll('.task-comments-btn').forEach(btn => {
    btn.addEventListener('click', e => {
      e.stopPropagation();
      app.toggleDetails(btn.dataset.id);
    });
  });
  app.listEl.querySelectorAll('.task-expand-btn').forEach(btn => {
    btn.addEventListener('click', e => {
      e.stopPropagation();
      app.toggleDetails(btn.dataset.id);
    });
  });
  // 📝 toggles the line's details.
  app.listEl.querySelectorAll('.task-has-notes').forEach(btn => {
    btn.addEventListener('click', e => {
      e.stopPropagation();
      app.toggleDetails(btn.dataset.id);
    });
  });

  // "Show more" button
  app.listEl.querySelectorAll('[data-draw-more]').forEach(btn => btn.addEventListener('click', () => {
    st.drawAll.add(btn.dataset.drawMore);
    render();
  }));
  const showMoreBtn = app.listEl.querySelector('#tasks-show-more-btn');
  if (showMoreBtn) {
    showMoreBtn.addEventListener('click', () => {
      st.closedLimit += 50;
      app.closedStale();   // asks for the longer page
    });
  }

  // Attach event listeners
  app.listEl.querySelectorAll('.task-checkbox input').forEach(cb => {
    cb.addEventListener('change', e => {
      const id = e.target.dataset.id;
      const completed = e.target.checked;
      if (completed) {
        app.tickTask(id).then(ticked => { if (!ticked) e.target.checked = false; });
      } else if (st.ticked.has(id)) {
        app.untickTask(id);
      } else {
        app.reopenTask(id).then(open => { if (!open) e.target.checked = true; });
      }
    });
  });

  app.listEl.querySelectorAll('.task-clickable-date').forEach(el => {
    el.addEventListener('click', e => {
      e.stopPropagation();
      const id = el.dataset.id;
      const field = el.dataset.field;
      const task = st.tasks.find(t => t.id === id);
      if (!task) return;
      openDatePicker(task[field] || '', d => {
        if (field === 'start_date') app.startOn([id], d);
        else app.updateTask(task, { [field]: d });
      }, el, todayStr());
    });
  });

  app.listEl.querySelectorAll('.task-comments-more').forEach(btn => {
    btn.addEventListener('click', e => { e.stopPropagation(); app.openEditModal(btn.dataset.id, { focusComment: true }); });
  });

  // Updates' Mark read: the task's news seen, its card stays.
  app.listEl.querySelectorAll('.task-read-btn').forEach(btn => {
    btn.addEventListener('click', e => {
      e.stopPropagation();
      if (btn.dataset.read) app.markUnseen(st.tasks.filter(t => t.id === btn.dataset.id));
      else app.markSeen(btn.dataset.id);
    });
  });

  app.listEl.querySelectorAll('.task-skip-btn').forEach(btn => {
    btn.addEventListener('click', e => { e.stopPropagation(); app.skipOccurrence(btn.dataset.id); });
  });


  // Double-click anywhere on a card, title and notes included, opens the
  // modal; only its controls keep their own.
  app.listEl.querySelectorAll('.task-item').forEach(el => {
    el.addEventListener('dblclick', e => {
      // Touch: two taps select and open (the tap handler), never more.
      if (st.lastPointerType === 'touch' || st.selectMode) return;
      if (e.target.closest('input, button, a, label, .task-clickable-date, .task-tag-filter')) return;
      window.getSelection()?.removeAllRanges();
      app.openEditModal(el.dataset.id);
    });
  });

  // Drag and drop
  st.touchDrop = null;
  if (st.activeView === 'plan') {
    app.setupBoardDragAndDrop();
  } else if (app.ORDERED[st.activeView] && !app.activeSort()) {
    app.setupDragAndDrop();
  }

  // Restore or clear selection after re-render
  if (st.selectedIds.size) {
    const visSet = new Set(app.visibleItems().map(el => el.dataset.id));
    st.selectedIds = new Set([...st.selectedIds].filter(id => visSet.has(id)));
    if (!visSet.has(st.selectedId)) st.selectedId = st.selectedIds.size ? [...st.selectedIds][0] : null;
    if (!visSet.has(st.anchorId))   st.anchorId = st.selectedId;
    app.updateSelectionClasses();
    // The selected card stays in sight when the drawing moved it (a key sent
    // it to another day or place). One scrolled away from, or still where it
    // was, is left there: ticking another card on a phone, with one tapped
    // earlier still selected, jumped the list to that one.
    const now = selectedBox();
    if (now && now.id === was?.id && was.bottom > 0 && was.top < innerHeight && now.top !== was.top) {
      now.el.scrollIntoView({ block: 'nearest' });
    }
  }

  // Click to select (clicks on checkbox/button/link are handled separately):
  // Shift+click a range from the anchor, Ctrl/Cmd+click one more or less.
  // A right-click on a selected card keeps the selection for its menu.
  app.listEl.querySelectorAll('.task-item').forEach(el => {
    el.addEventListener('mousedown', e => {
      if (st.selectMode || e.target.closest('input, button, a, .task-checkbox')) return;   // selecting: the click toggles
      const id = el.dataset.id;
      if (app.onTag(e)) return;   // the click filters; a drag needs no selection
      if (e.button !== 0 && st.selectedIds.has(id)) return;
      if (e.shiftKey && st.selectedId) { e.preventDefault(); app.extendSelection(id); }
      else if (e.ctrlKey || e.metaKey) { e.preventDefault(); app.toggleSelection(id); }
      else if (!app.unsaved() || app.opening().task.id === id) {   // else the click asks: a drag has none
        // Selected now, expanded when the button comes up: a press that
        // starts a drag leaves the card a line (pressPending, released below).
        st.pressedCard = el;
        st.pressPending = id;
        try { app.setSelected(id); } finally { st.pressedCard = null; }
      }
    });
    // (Touch: the tap handler in tasks.js.)
    el.addEventListener('click', e => {
      if (st.lastPointerType === 'touch' || st.selectMode || e.shiftKey && st.selectedId || e.ctrlKey || e.metaKey) return;
      if (app.onTag(e) || e.target.closest('input, button, a, label, .task-clickable-date, .enlargeable')) return;
      const id = el.dataset.id;
      if (!app.unsaved() && st.selectedIds.size === 1 && st.selectedId === id) return;   // the press chose it
      st.pressedCard = el;
      try { app.chooseTask(id); } finally { st.pressedCard = null; }
    });
  });
}

// A press that ends without a drag (dragstart clears pressPending) expands
// the card it selected, as a selection does (expandSelected): the whole
// title, or its details while they are open on the way.
st.pressPending = null;
document.addEventListener('mouseup', () => {
  const id = st.pressPending;
  st.pressPending = null;
  if (!id || st.selectedIds.size !== 1 || st.selectedId !== id || id === st.expandedId) return;
  st.pressedCard = app.listEl?.querySelector(`.task-item[data-id="${CSS.escape(id)}"]`) || null;
  if (!st.pressedCard) return;
  try { app.expandSelected(id); } finally { st.pressedCard = null; }
}, true);

// The tasks still to do among `tasks`: what a section or a limit counts
// (not one ticked off that still shows).
const live = tasks => st.ticked.size ? tasks.filter(t => !st.ticked.has(t.id)) : tasks;

function render() {
  app.tickedHere();   // another tab, grouping, sort or filter: the ticked tasks go
  app.closedStale();   // the Closed view: another filter by now, asked for again
  app.applyGroup();   // who can be assigned may have arrived since
  app.syncClosedLink();
  partEl.hidden = !lacksSome();
  tellUpdates();
  app.syncFilterShown();   // the filter in words, while its field is closed
  const filtered = app.filterTasks();
  // A filter tab as a board: its tasks (filterTasks) in their sections, and
  // nothing to say when there are none.
  const orderedTasks = inViewOrder(filtered);
  const nothing = st.activeView === 'plan' ? !!st.tab && !filtered.length : orderedTasks.length === 0;
  if (nothing) {
    renderEmpty();
    app.follow();
    return;
  }
  const was = selectedBox();
  putHtml(app.listEl, st.activeView === 'plan' ? planHTML(filtered) : listHTML(orderedTasks));
  app.fitRows();
  highlightIn(app.listEl);
  renderFigures(app.listEl);
  wireListHandlers(was);
  app.follow();   // the panel's task may have changed, or gone
}

// Where the selected card is on screen, and which it is; null when none is drawn.
function selectedBox() {
  const el = st.selectedId && app.listEl.querySelector(`.task-item[data-id="${CSS.escape(st.selectedId)}"]`);
  if (!el) return null;
  const { top, bottom } = el.getBoundingClientRect();
  return { el, id: st.selectedId, top, bottom };
}

// On Updates (templates/updates.html) the page keeps its heading's button,
// its sections and their counts (js/updates.js): it is told how many cards
// there are (whatever the filter shows of them) and how many are unread,
// and asks for all the tasks' news to be read (Mark all read) or put back
// (Undo), for who may write tasks; each answers those of its tasks it was done to.
const readsHere = app.initUpdates && app.appEl.dataset.writes === '1';
function tellUpdates() {
  if (!app.initUpdates) return;
  document.dispatchEvent(new CustomEvent('zone:updates-tasks', { detail: { shown: st.tasks.length, unread: app.updatesNow().length, part: lacksSome() } }));
}
if (readsHere) {
  document.addEventListener('zone:updates-read', e => e.detail.wait.push(app.markAllSeen()));
  document.addEventListener('zone:updates-unread', e => e.detail.wait.push(app.markUnseen(e.detail.tasks || [])));
}

return { htmlOf, render };
}
