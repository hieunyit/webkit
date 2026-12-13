// Reusable flat-config block with the plugin frontend rules (also usable from a project's own eslint.config).
import { plugin } from './rules.mjs';

export { plugin, pluginOf } from './rules.mjs';

const NETWORK = 'use the typed client from @hieunyit/webkit-core (CSRF, If-Match, problem+json; api.upload for files with progress); raw network access is not allowed in plugins';

const SELVES = ['window', 'globalThis', 'self', 'top', 'parent', 'frames'];
// Other ways out of the page or into storage shared with the core (T4).
const RAW_GLOBALS = [
  ...['RTCPeerConnection', 'WebTransport'].map((name) => ({ name, message: NETWORK })),
  ...['Worker', 'SharedWorker', 'ServiceWorker'].map((name) => ({ name, message: 'a worker runs code these rules do not see' })),
  ...['indexedDB', 'caches', 'cookieStore', 'BroadcastChannel'].map((name) => ({ name, message: 'browser storage and channels are shared with the core; use namespaced localStorage' })),
];

/**
 * @param {{files: string[], parser?: object, severity?: 'error' | 'warn'}} opts severity 'warn' for trusted plugins
 *   (isolation: trusted, plugin-contract §R.3): every rule reports, none blocks.
 */
export function pluginRules({ files, parser, severity = 'error' }) {
  const sev = severity;
  return [
    {
      files,
      plugins: { 'webkit-plugin': plugin },
      languageOptions: {
        ...(parser ? { parser } : {}),
        ecmaVersion: 2022,
        sourceType: 'module',
        parserOptions: { ecmaFeatures: { jsx: true } },
      },
      // noInlineConfig: `/* eslint-disable */` and `// eslint-disable-next-line` must not switch these rules off (P5).
      linterOptions: { noInlineConfig: true, reportUnusedDisableDirectives: 'error' },
      rules: {
        'webkit-plugin/boundaries': sev,
        'webkit-plugin/storage-namespace': sev,
        'webkit-plugin/no-external-navigation': sev,
        'webkit-plugin/no-computed-global': sev,
        'webkit-plugin/no-global-alias': sev,
        'webkit-plugin/no-beacon-element': sev,
        'webkit-plugin/discouraged': 'warn',
        'no-eval': sev,
        'no-implied-eval': sev,
        'no-new-func': sev,
        'no-script-url': sev,
        'no-restricted-globals': [
          sev,
          { name: 'fetch', message: NETWORK },
          { name: 'XMLHttpRequest', message: NETWORK },
          { name: 'WebSocket', message: NETWORK },
          { name: 'EventSource', message: NETWORK },
          ...RAW_GLOBALS,
          { name: 'Function', message: 'new Function is eval' },
          { name: 'eval', message: 'eval is not allowed in plugins' },
        ],
        'no-restricted-properties': [
          sev,
          ...['window', 'globalThis', 'self', 'top', 'parent', 'frames'].flatMap((object) => [
            { object, property: 'fetch', message: NETWORK },
            { object, property: 'XMLHttpRequest', message: NETWORK },
            { object, property: 'WebSocket', message: NETWORK },
            { object, property: 'EventSource', message: NETWORK },
            { object, property: 'eval', message: 'eval is not allowed in plugins' },
            { object, property: 'Function', message: 'new Function is eval' },
            { object, property: 'window', message: 'aliasing the global object is not allowed in plugins' },
            { object, property: 'self', message: 'aliasing the global object is not allowed in plugins' },
            { object, property: 'globalThis', message: 'aliasing the global object is not allowed in plugins' },
            { object, property: 'top', message: 'aliasing the global object is not allowed in plugins' },
            { object, property: 'parent', message: 'aliasing the global object is not allowed in plugins' },
            { object, property: 'frames', message: 'aliasing the global object is not allowed in plugins' },
          ]),
          ...SELVES.flatMap((object) => RAW_GLOBALS.map(({ name, message }) => ({ object, property: name, message }))),
          ...['ownerDocument', 'contentWindow', 'contentDocument'].map((property) => ({ property, message: `${property} is another name for document/window, which hides the global being used` })),
          { property: 'sendBeacon', message: NETWORK },
          { property: 'serviceWorker', message: 'a service worker sees every request of the app' },
          { property: 'srcdoc', message: 'srcdoc is HTML parsing' },
          { property: 'defaultView', message: 'defaultView is not allowed in plugins (it aliases window)' },
          { property: 'setHTMLUnsafe', message: 'setHTMLUnsafe is not allowed in plugins' },
          { object: 'document', property: 'write', message: 'document.write is not allowed in plugins' },
          { object: 'document', property: 'writeln', message: 'document.write is not allowed in plugins' },
          { object: 'document', property: 'cookie', message: 'cookies belong to the core session' },
        ],
        'no-restricted-syntax': [
          sev,
          { selector: "JSXAttribute[name.name='dangerouslySetInnerHTML']", message: 'dangerouslySetInnerHTML is not allowed in plugins' },
          { selector: "Property[key.name='dangerouslySetInnerHTML']", message: 'dangerouslySetInnerHTML is not allowed in plugins' },
          { selector: "AssignmentExpression > MemberExpression.left[property.name=/^(innerHTML|outerHTML)$/]", message: 'innerHTML/outerHTML assignment is not allowed in plugins' },
          { selector: "AssignmentExpression > MemberExpression.left[computed=true][property.value=/^(innerHTML|outerHTML)$/]", message: 'innerHTML/outerHTML assignment is not allowed in plugins' },
          { selector: "MemberExpression[computed=true][property.value='setHTMLUnsafe']", message: 'setHTMLUnsafe is not allowed in plugins' },
          { selector: "CallExpression[callee.property.name='insertAdjacentHTML']", message: 'insertAdjacentHTML is not allowed in plugins' },
          { selector: "CallExpression[callee.computed=true][callee.property.value='insertAdjacentHTML']", message: 'insertAdjacentHTML is not allowed in plugins' },
          { selector: "CallExpression[callee.property.name='createContextualFragment']", message: 'HTML parsing is not allowed in plugins' },
          { selector: "CallExpression[callee.computed=true][callee.property.value='createContextualFragment']", message: 'HTML parsing is not allowed in plugins' },
          { selector: "MemberExpression[property.name='constructor']", message: 'accessing .constructor is not allowed in plugins (Function constructor bypass)' },
          { selector: "MemberExpression[computed=true][property.value='constructor']", message: 'accessing .constructor is not allowed in plugins (Function constructor bypass)' },
          { selector: "ObjectPattern > Property[key.name='constructor']", message: 'accessing .constructor is not allowed in plugins (Function constructor bypass)' },
          { selector: "ObjectPattern > Property[key.value='constructor']", message: 'accessing .constructor is not allowed in plugins (Function constructor bypass)' },
          { selector: "ObjectExpression > Property[key.name=/^(innerHTML|outerHTML|srcdoc|srcDoc)$/]", message: 'HTML strings are not allowed in plugins' },
          { selector: "ObjectExpression > Property[key.value=/^(innerHTML|outerHTML|srcdoc|srcDoc|dangerouslySetInnerHTML)$/]", message: 'HTML strings are not allowed in plugins' },
        ],
      },
    },
  ];
}
