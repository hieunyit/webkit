import js from '@eslint/js';
import tseslint from 'typescript-eslint';
import boundaries from 'eslint-plugin-boundaries';
import reactHooks from 'eslint-plugin-react-hooks';

export default tseslint.config(
  {
    ignores: ['**/dist/**', '**/node_modules/**', '**/storybook-static/**', 'scripts/**'],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ['packages/**/*.{ts,tsx}', 'apps/**/*.{ts,tsx}'],
    plugins: {
      boundaries,
      'react-hooks': reactHooks,
    },
    settings: {
      // Resolver TS: bắt cả import chéo không đuôi (`../other`), alias và đường dẫn tương đối vào packages/*/src.
      'import/resolver': {
        typescript: {
          alwaysTryTypes: true,
          noWarnOnMultipleProjects: true,
          project: ['packages/*/tsconfig.json', 'apps/*/tsconfig.json'],
        },
        node: true,
      },
      'boundaries/include': ['packages/**/*', 'apps/**/*'],
      // `mode: 'full'` is deprecated in eslint-plugin-boundaries 7 (warning only); its suggested replacement
      // `partialMatch: false` stops classifying these patterns, so tests/lint-boundaries.test.ts would fail.
      'boundaries/elements': [
        { type: 'core', pattern: 'packages/webkit-core/src/**/*', mode: 'full' },
        { type: 'ui', pattern: 'packages/webkit-ui/src/**/*', mode: 'full' },
        { type: 'app', pattern: 'packages/webkit-app/src/**/*', mode: 'full' },
        {
          type: 'module',
          pattern: 'apps/*/src/modules/*/**/*',
          capture: ['appName', 'moduleName'],
          mode: 'full',
        },
        { type: 'host', pattern: 'apps/*/src/**/*', mode: 'full' },
      ],
    },
    rules: {
      // Only the two classic rules; the React Compiler rules of `recommended` are not enabled.
      'react-hooks/rules-of-hooks': 'error',
      'react-hooks/exhaustive-deps': 'error',
      '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_' }],
      '@typescript-eslint/no-explicit-any': 'off',
      'no-restricted-imports': [
        'error',
        {
          patterns: [
            {
              group: [
                '@hieunyit/webkit-core/*',
                '@hieunyit/webkit-app/*',
                '@hieunyit/webkit-ui/*',
                '!@hieunyit/webkit-ui/styles.css',
              ],
              message: 'Deep imports from webkit framework packages are forbidden. Import from package root.',
            },
            {
              group: ['**/packages/webkit-*/**', '**/webkit-core/src/**', '**/webkit-ui/src/**', '**/webkit-app/src/**'],
              message: 'Relative imports into framework package sources are forbidden. Import from the package root.',
            },
          ],
        },
      ],
      // eslint-plugin-boundaries v7: `dependencies` rule with object selectors (was `element-types` + string selectors).
      'boundaries/dependencies': [
        'error',
        {
          default: 'disallow',
          policies: [
            { from: { element: { type: 'core' } }, allow: { to: { element: { types: ['core'] } } } },
            { from: { element: { type: 'ui' } }, allow: { to: { element: { types: ['ui', 'core'] } } } },
            { from: { element: { type: 'app' } }, allow: { to: { element: { types: ['app', 'ui', 'core'] } } } },
            {
              from: { element: { type: 'module' } },
              allow: [
                { to: { element: { types: ['core', 'ui', 'app'] } } },
                { to: { element: { type: 'module', captured: { moduleName: '{{ from.element.captured.moduleName }}' } } } },
              ],
            },
            { from: { element: { type: 'host' } }, allow: { to: { element: { types: ['host', 'module', 'app', 'ui', 'core'] } } } },
          ],
        },
      ],
    },
  },
);
