// ESLint for the browser's code: public/*.js, public/js/ and public/js/visual/ (public/vendor/
// is other people's). It runs in the tools image (tests/test_js_lint.py, a
// part of ./run.sh test), which installs what package-lock.json names.
//
// Few rules, each for a mistake nothing else catches before a browser runs
// the line: a name that isn't there (no-undef), a function or class used
// above its definition where that fails (no-use-before-define; a variable
// used in a function defined above it is fine, hence variables: false), ==
// where === was meant, and what is left over (no-unused-vars).
//
// The browser's names are listed here, each one the code uses: a new one is
// added with its first use, so a misspelled name is still found.
const browser = [
  'window', 'document', 'navigator', 'screen', 'location', 'history', 'localStorage', 'sessionStorage',
  'console', 'fetch', 'setTimeout', 'clearTimeout', 'setInterval',
  'requestAnimationFrame', 'cancelAnimationFrame', 'queueMicrotask', 'performance', 'crypto', 'alert', 'confirm',
  'getComputedStyle', 'getSelection', 'matchMedia', 'innerHeight',
  'AbortController', 'AbortSignal', 'CSS', 'CustomEvent', 'DOMParser', 'Event', 'FormData', 'HTMLFormElement', 'Node', 'NodeFilter',
  'MutationObserver', 'Option', 'ResizeObserver', 'Response', 'TextEncoder', 'URL', 'URLSearchParams',
  'hljs', // highlight.js, loaded by the layout before the modules (public/vendor/highlight/)
];

// A write goes through js/pagewrite.js, which names the user the page was
// opened for (Whom a page was opened for in docs/spec/security.md). So no
// bare fetch says a method, or takes options the rule can't read (a name, a
// spread, a Request); a GET with its headers, signal or cache passes. A save of the
// editor's text names its user in its form (editor_user): its line says so.
const named = (what, name) => `:matches([${what}.name="${name}"], [${what}.object.name=/^(window|globalThis|self)$/][${what}.property.name="${name}"])`;
const bareFetch = `CallExpression${named('callee', 'fetch')}`;
const throughPageWrite = 'A write goes through sendWrite (js/pagewrite.js), which names the user the page was opened for.';
const bareXhr = { selector: `NewExpression${named('callee', 'XMLHttpRequest')}`, message: throughPageWrite };
const bareWrites = [
  { selector: `${bareFetch}[arguments.length>1][arguments.1.type!="ObjectExpression"]`, message: throughPageWrite },
  { selector: `${bareFetch} > SpreadElement`, message: throughPageWrite },
  { selector: `${bareFetch} > ObjectExpression > :matches(SpreadElement, Property[computed=true], Property[key.name="method"], Property[key.value="method"])`, message: throughPageWrite },
  { selector: `NewExpression${named('callee', 'Request')}`, message: throughPageWrite },
  { selector: 'MemberExpression[property.name="sendBeacon"]', message: throughPageWrite },
];

export default [
  {
    files: ['public/*.js', 'public/js/*.js', 'public/js/visual/*.js'],
    languageOptions: {
      ecmaVersion: 2024,
      sourceType: 'module',
      globals: Object.fromEntries(browser.map(name => [name, 'readonly'])),
    },
    linterOptions: { reportUnusedDisableDirectives: 'error' },
    rules: {
      'no-undef': 'error',
      'no-use-before-define': ['error', { functions: false, classes: true, variables: false }],
      eqeqeq: ['error', 'always', { null: 'ignore' }],
      'no-unused-vars': ['error', { args: 'none', caughtErrors: 'none' }],
      'no-restricted-syntax': ['error', ...bareWrites, bareXhr],
    },
  },
  {
    files: ['public/js/pagewrite.js'],   // where the name is put on
    rules: { 'no-restricted-syntax': 'off' },
  },
  {
    files: ['public/js/importform.js'],  // it needs an upload's progress, and sends pageUserHeader()
    rules: { 'no-restricted-syntax': ['error', ...bareWrites] },
  },
];
