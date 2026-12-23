// A task app's drag and drop with the mouse (tasks.js initTasksInstance):
// the Plan board's days and sections, the manual order of Open and Focus.
// Each render wires the cards (setupBoardDragAndDrop, setupDragAndDrop) and
// sets st.touchDrop, through which js/tasktouch.js drops a card carried by
// a finger. What it uses of the app comes in app (its state in app.st).
import { dragChip } from './taskutil.js';

export function initTaskDnd(app) {
const { st } = app;

// The browser's drag image is the chip below and right of the pointer
// (transparent padding puts it there), not the card under it: the browser
// takes a picture of it, off screen, as the drag starts, so it may go then.
function carryChip(e, item) {
  const image = document.createElement('div');
  image.className = 'task-drag-image';
  image.appendChild(dragChip(item));
  document.body.appendChild(image);
  e.dataTransfer.setDragImage(image, 0, 0);
  setTimeout(() => image.remove());
}

// The line where a card dragged in an order lands is on one card at a time
// and changes only when that card or its side does. It stays while the
// pointer crosses the card's insides (each fires a dragleave that bubbles
// up to the card) and the gap between two cards (no card's: the list's
// own), so it doesn't flicker. A drop in the gap lands at the line
// (dropAt, set by the view's setup).
let marked = null, markedSide = null, dropAt = null;
function markDrop(item, side) {
  if (item === marked && side === markedSide) return;
  marked?.classList.remove('task-drop-before', 'task-drop-after');
  marked = item; markedSide = side;
  item?.classList.add(`task-drop-${side}`);
}
document.addEventListener('dragover', e => {
  if (!marked) return;
  if (e.target === app.listEl) { e.preventDefault(); return; }   // in the gap: the line stays
  if (!app.listEl.contains(e.target) || !e.target.closest('.task-item')) markDrop(null);
});
app.listEl.addEventListener('drop', e => {
  if (e.target !== app.listEl || !marked) return;
  e.preventDefault();
  const item = marked, side = markedSide;
  markDrop(null);
  dropAt?.(item, side);
});

// Plan board: make cards draggable; the list-level dragover/drop handlers
// (attached once at init) re-plan the task to the section it's dropped on.
// A drop on a card in a section (`data-ordered`) lands above or below it,
// as on Open: on another day it also starts the task there (another
// person's section assigns it, another list's moves it: dropWrite).
// Elsewhere a drop on a card is a drop on its section.
const orderedCard = item => !!app.boardDivider(item)?.dataset.ordered;
function setupBoardDragAndDrop() {
  async function executeBoardItemDrop(target, side) {
    const targetId = target.dataset.id;
    if (!st.draggedId || targetId === st.draggedId) return;
    const id = st.draggedId;
    const draggedEl = app.listEl.querySelector(`.task-item[data-id="${CSS.escape(id)}"]`);
    const draggedDiv = draggedEl && app.boardDivider(draggedEl);
    const targetDiv = app.boardDivider(target);
    app.clearBoardDropOver();
    if (!targetDiv?.dataset.dropBucket) return;
    const same = draggedDiv === targetDiv;
    // Later is a range: a task from elsewhere asks for its date first, as
    // on the heading, and lands where Open's order puts it.
    const writes = targetDiv.dataset.dropDay || targetDiv.dataset.dropPerson !== undefined || targetDiv.dataset.dropList !== undefined;
    if (!targetDiv.dataset.ordered || (!same && !writes)) {
      if (!same) app.dropOnBucket(id, targetDiv);
      return;
    }
    const list = app.planSectionIds(targetDiv).filter(x => x !== id);
    list.splice(list.indexOf(targetId) + (side === 'after' ? 1 : 0), 0, id);
    if (!same && !await app.dropWrite(id, targetDiv)) return;
    if (app.sameSpace(id, targetId)) app.placeShown(list, [id]);   // by another space's task: no move in the order
  }

  st.touchDrop = {
    sided: t => t.classList.contains('task-item') && orderedCard(t),
    target: el => {
      const item = el.closest('.task-item');
      if (item) return item.dataset.id === st.draggedId ? null : item;
      const div = app.boardDivider(el);
      return div && div.dataset.dropBucket ? div : null;
    },
    drop: (target, side) => target.classList.contains('task-item')
      ? executeBoardItemDrop(target, side) : app.dropOnBucket(st.draggedId, target),
  };

  dropAt = executeBoardItemDrop;

  app.listEl.querySelectorAll('.task-item[data-drag]').forEach(item => {
    item.addEventListener('dragstart', e => {
      // Touch has its own long-press drag (see touchDrop); selecting, nothing drags.
      if (st.lastPointerType === 'touch' || st.selectMode) { e.preventDefault(); return; }
      if (e.target !== item) return;   // a link or picture in the card, dragged as itself: not the card
      st.pressPending = null;   // dragged: the press doesn't expand it
      st.draggedId = item.dataset.id;
      item.classList.add('task-dragging');
      e.dataTransfer.effectAllowed = 'move';
      carryChip(e, item);
    });
    item.addEventListener('dragend', () => {
      item.classList.remove('task-dragging');
      st.draggedId = null;
      st.pressed = false;   // the press this drag began with: a drag has no mouseup
      app.clearBoardDropOver();
      markDrop(null);
      app.listEl.querySelectorAll('.task-drag-over')
        .forEach(el => el.classList.remove('task-drag-over'));
      app.follow();
    });
    item.addEventListener('dragover', e => {
      if (!st.draggedId) return;
      e.preventDefault();
      e.stopPropagation();  // suppress list-level bucket-highlight when over a task item
      e.dataTransfer.dropEffect = 'move';
      if (item.dataset.id === st.draggedId) { markDrop(null); return; }
      if (!orderedCard(item)) { markDrop(null); item.classList.add('task-drag-over'); return; }
      app.clearBoardDropOver();
      markDrop(item, app.dropSide(item, e.clientY));
    });
    item.addEventListener('dragleave', () => item.classList.remove('task-drag-over'));
    item.addEventListener('drop', e => {
      e.preventDefault();
      e.stopPropagation();  // prevent list-level handler from also firing
      item.classList.remove('task-drag-over');
      markDrop(null);
      executeBoardItemDrop(item, app.dropSide(item, e.clientY));
    });
  });
}

// Open and Today: a card dropped on a card lands above or below it.
function setupDragAndDrop() {
  function executeDrop(targetId, side) {
    if (!st.draggedId || targetId === st.draggedId) return;
    app.orderDrop(targetId, side);
  }
  st.touchDrop = {
    sided: true,
    target: el => {
      const item = el.closest('.task-item[data-drag]');
      return item && item.dataset.id !== st.draggedId ? item : null;
    },
    drop: (target, side) => executeDrop(target.dataset.id, side),
  };

  dropAt = (target, side) => executeDrop(target.dataset.id, side);

  const items = app.listEl.querySelectorAll('.task-item[data-drag]');
  items.forEach(item => {
    item.addEventListener('dragstart', e => {
      if (st.lastPointerType === 'touch' || st.selectMode) { e.preventDefault(); return; }
      if (e.target !== item) return;   // a link or picture in the card, dragged as itself: not the card
      st.pressPending = null;   // dragged: the press doesn't expand it
      st.draggedId = item.dataset.id;
      item.classList.add('task-dragging');
      e.dataTransfer.effectAllowed = 'move';
      carryChip(e, item);
    });
    item.addEventListener('dragend', () => {
      item.classList.remove('task-dragging');
      st.draggedId = null;
      st.pressed = false;   // the press this drag began with: a drag has no mouseup
      markDrop(null);
      app.follow();
    });
    item.addEventListener('dragover', e => {
      if (!st.draggedId) return;   // not a card's drag (a link, a file): no line, no drop
      e.preventDefault();
      e.dataTransfer.dropEffect = 'move';
      markDrop(item.dataset.id === st.draggedId ? null : item, app.dropSide(item, e.clientY));
    });
    item.addEventListener('drop', e => {
      e.preventDefault();
      markDrop(null);
      executeDrop(item.dataset.id, app.dropSide(item, e.clientY));
    });
  });
}

return { setupBoardDragAndDrop, setupDragAndDrop };
}
