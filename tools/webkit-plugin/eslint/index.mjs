// Reusable flat-config block with the plugin frontend rules (also usable from a project's own eslint.config).
import { plugin } from './rules.mjs';

export { plugin, pluginOf } from './rules.mjs';

const NETWORK = 'use the typed client from @hieunyit/webkit-core (CSRF, If-Match, problem+json; api.upload for files with progress); raw network access is not allowed in plugins';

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
          { name: 'Function', message: 'new Function is eval' },
          { name: 'eval', message: 'eval is not allowed in plugins' },
        ],
        'no-restricted-properties': [
          sev,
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
          sev,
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
