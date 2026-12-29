import { openEnlarged } from './enlarge.js';
import { HIGHLIGHT_CODE, renderFigures } from './figures.js';
import { html, putHtml } from './html.js';
import { ICONS } from './icons.js';

// ── Presentation mode ─────────────────────────────────────────────────────────

(function () {
  // The presentation this tab was in opens again on its page (below), also
  // after that page's editor; any other address of the app ends it. Read
  // decoded: a link may write a slug's `(` as %28.
  const slugAt = path => {
    try { return decodeURIComponent(path.replace(/^\/(page|edit)\//, '')); } catch (_) { return path; }
  };
  let kept = null;
  try {
    kept = JSON.parse(sessionStorage.getItem('zone_pres') || 'null');
    if (kept && slugAt(kept.slug) !== slugAt(window.location.pathname)) {
      kept = null;
      sessionStorage.removeItem('zone_pres');
    }
  } catch (_) { /* no storage: nothing is kept */ }

  const presentBtn = document.getElementById('present-btn');
  if (!presentBtn) return;

  let overlay = null;
  let slides = [];
  let currentSlide = 0;

  // Each h1, h2, h3 starts a new slide. Content following a heading belongs to it.
  // The page H1 (from the page header) always opens the first slide.
  function buildSlides() {
    const article = document.querySelector('.page-content');
    if (!article) return [];

    const groups = [];

    // Open first slide with the page H1 — intro slide has no specific section
    let current = document.createElement('div');
    current.className = 'slide-body page-content';
    current.dataset.rendered = '';
    current.dataset.editHref = '';
    const pageH1 = document.querySelector('.page-header h1');
    if (pageH1) {
      const h = document.createElement('h1');
      h.textContent = pageH1.textContent;
      current.appendChild(h);
    }

    for (const node of article.children) {
      // Folded sections (js/fold.js) show on their slides.
      const clone = node.cloneNode(true);
      if (clone.hasAttribute('data-fold-hidden')) {
        clone.removeAttribute('hidden');
        clone.removeAttribute('data-fold-hidden');
      }
      const isH2 = node.matches('div.section-header') || node.tagName === 'H2';
      if (isH2 || node.tagName === 'H3') {
        if (current.children.length) groups.push(current);
        current = document.createElement('div');
        current.className = 'slide-body page-content';
        current.dataset.rendered = '';
        // The slide's edit button is the section's ✎
        const editLink = node.querySelector('.section-edit-btn');
        current.dataset.editHref = editLink ? editLink.getAttribute('href') : '';
      }
      current.appendChild(clone);
    }
    if (current.children.length) groups.push(current);

    return groups;
  }

  function showSlide(n) {
    currentSlide = n;
    const body = overlay.querySelector('.slide-body-wrap');
    body.innerHTML = '';
    body.appendChild(slides[n].cloneNode(true));
    // Clones don't inherit event listeners: an image opens enlarged by its
    // own, and what the page's figures are marked with (js/enlarge.js) goes.
    body.querySelectorAll('.enlargeable').forEach(el => {
      el.classList.remove('enlargeable');
      for (const a of ['tabindex', 'role', 'aria-label']) el.removeAttribute(a);
    });
    body.querySelectorAll('img').forEach(img => {
      img.addEventListener('click', () => openEnlarged(img));
    });
    overlay.querySelector('.slide-counter').textContent = `${n + 1} / ${slides.length}`;
    overlay.querySelector('.slide-progress-fill').style.width =
      `${((n + 1) / slides.length) * 100}%`;
    // Re-run syntax highlighting on code blocks inside the new slide
    body.querySelectorAll(HIGHLIGHT_CODE).forEach(block => {
      if (window.hljs) window.hljs.highlightElement(block);
    });
    renderFigures(body);
    body.scrollTop = 0;

    // Update the edit button href for this slide's section
    const slug = window.location.pathname.replace(/^\/page\//, '');
    const editHref = slides[n].dataset.editHref || `/edit/${slug}`;
    const presEditBtn = overlay.querySelector('.pres-edit-btn');
    if (presEditBtn) presEditBtn.href = editHref;

    // Where the presentation is, for this tab alone: a reload, or the way to
    // the editor and back, opens it there again.
    sessionStorage.setItem('zone_pres', JSON.stringify({ slug, slide: n }));
  }

  function openPresentation(startAt) {
    // One at a time: p while presenting (or Present in the menu) opened a
    // second overlay over the first, and Esc closed only that one.
    if (overlay) return;
    slides = buildSlides();
    if (!slides.length) return;

    overlay = document.createElement('div');
    overlay.className = 'presentation-overlay';
    putHtml(overlay, html`
      <div class="presentation-slide">
        <div class="slide-body-wrap"></div>
      </div>
      <div class="presentation-controls">
        <span class="slide-counter"></span>
        <div class="slide-progress"><div class="slide-progress-fill"></div></div>
      </div>
      <a class="pres-edit-btn" title="Edit section" href="#">${ICONS.edit}</a>`);

    // Block wheel events from reaching the page behind; navigate slides on scroll
    let _wheelCooldown = false;
    overlay.addEventListener('wheel', e => {
      e.preventDefault();
      if (_wheelCooldown) return;
      _wheelCooldown = true;
      setTimeout(() => { _wheelCooldown = false; }, 400);
      if (e.deltaY > 0 || e.deltaX > 0) {
        if (currentSlide < slides.length - 1) showSlide(currentSlide + 1);
      } else {
        if (currentSlide > 0) showSlide(currentSlide - 1);
      }
    }, { passive: false });

    document.body.appendChild(overlay);

    const resumeAt = (typeof startAt === 'number')
      ? Math.min(startAt, slides.length - 1)
      : Math.min(currentSlide, slides.length - 1);
    showSlide(resumeAt);
    document.addEventListener('keydown', onPresentKey);
  }

  function closePresentation() {
    if (overlay) { overlay.remove(); overlay = null; }
    document.removeEventListener('keydown', onPresentKey);
    sessionStorage.removeItem('zone_pres');
  }

  function onPresentKey(e) {
    // Suppress other keybindings during presentation
    if (e.ctrlKey || e.metaKey || e.altKey) { e.stopPropagation(); return; }
    if (e.key === 'ArrowRight' || e.key === 'ArrowDown' || e.key === 'PageDown') {
      e.preventDefault();
      if (currentSlide < slides.length - 1) showSlide(currentSlide + 1);
    } else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp' || e.key === 'PageUp') {
      e.preventDefault();
      if (currentSlide > 0) showSlide(currentSlide - 1);
    } else if (e.key === 'Escape') {
      closePresentation();
    } else if (e.key === 'e') {
      e.preventDefault();
      const editBtn = overlay && overlay.querySelector('.pres-edit-btn');
      if (editBtn) editBtn.click();
    }
  }

  // The ⋯ menu offers Present only when the page has headings (hidden in the HTML).
  function syncPresentBtn() {
    presentBtn.hidden = !document.querySelector('.page-content h1, .page-content h2, .page-content h3');
  }
  requestAnimationFrame(syncPresentBtn);
  window.addEventListener('pageshow', syncPresentBtn);

  presentBtn.addEventListener('click', openPresentation);

  if (kept) requestAnimationFrame(() => openPresentation(kept.slide));
}());
