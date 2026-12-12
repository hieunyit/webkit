// Reusable flat-config block with the plugin frontend rules (also usable from a project's own eslint.config).
import { plugin } from './rules.mjs';

export { plugin, pluginOf } from './rules.mjs';

const NETWORK = 'use the typed client from @hieunyit/webkit-core (CSRF, If-Match, problem+json); raw network access is not allowed in plugins';

/** @param {{files: string[], parser?: object}} opts */
export function pluginRules({ files, parser }) {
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
        'webkit-plugin/boundaries': 'error',
        'webkit-plugin/storage-namespace': 'error',
        'webkit-plugin/no-external-navigation': 'error',
        'webkit-plugin/no-computed-global': 'error',
        'webkit-plugin/no-global-alias': 'error',
        'webkit-plugin/no-beacon-element': 'error',
        'no-eval': 'error',
        'no-implied-eval': 'error',
        'no-new-func': 'error',
        'no-script-url': 'error',
        'no-restricted-globals': [
          'error',
          { name: 'fetch', message: NETWORK },
          { name: 'XMLHttpRequest', message: NETWORK },
          { name: 'WebSocket', message: NETWORK },
          { name: 'EventSource', message: NETWORK },
          { name: 'Function', message: 'new Function is eval' },
          { name: 'eval', message: 'eval is not allowed in plugins' },
        ],
        'no-restricted-properties': [
          'error',
          ...['window', 'globalThis', 'self'].flatMap((object) => [
            { object, property: 'fetch', message: NETWORK },
            { object, property: 'XMLHttpRequest', message: NETWORK },
            { object, property: 'WebSocket', message: NETWORK },
            { object, property: 'EventSource', message: NETWORK },
            { object, property: 'eval', message: 'eval is not allowed in plugins' },
            { object, property: 'Function', message: 'new Function is eval' },
          ]),
          { object: 'navigator', property: 'sendBeacon', message: NETWORK },
          { object: 'document', property: 'write', message: 'document.write is not allowed in plugins' },
          { object: 'document', property: 'writeln', message: 'document.write is not allowed in plugins' },
          { object: 'document', property: 'cookie', message: 'cookies belong to the core session' },
        ],
        'no-restricted-syntax': [
          'error',
          { selector: "JSXAttribute[name.name='dangerouslySetInnerHTML']", message: 'dangerouslySetInnerHTML is not allowed in plugins' },
          { selector: "Property[key.name='dangerouslySetInnerHTML']", message: 'dangerouslySetInnerHTML is not allowed in plugins' },
          { selector: "AssignmentExpression > MemberExpression.left[property.name=/^(innerHTML|outerHTML)$/]", message: 'innerHTML/outerHTML assignment is not allowed in plugins' },
          { selector: "CallExpression[callee.property.name='insertAdjacentHTML']", message: 'insertAdjacentHTML is not allowed in plugins' },
          { selector: "CallExpression[callee.property.name='createContextualFragment']", message: 'HTML parsing is not allowed in plugins' },
        ],
      },
    },
  ];
}
