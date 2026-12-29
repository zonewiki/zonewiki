// Whether the page is shown for sharing the screen (toggleSharing in
// actions.js). It imports nothing: the task app and the completion ask it
// while the page's modules are still being set up, and actions.js, which
// imports them, would close a cycle.
export function sharingOn() { return document.documentElement.classList.contains('sharing'); }
// The cookie that keeps it, by the name the server gives it (data-sharing-cookie).
export const sharingCookie = () => document.documentElement.dataset.sharingCookie || 'zone-sharing';
