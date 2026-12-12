import js from '@eslint/js';
import tseslint from 'typescript-eslint';
import boundaries from 'eslint-plugin-boundaries';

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
      'boundaries/element-types': [
        'error',
        {
          default: 'disallow',
          rules: [
            { from: 'core', allow: ['core'] },
            { from: 'ui', allow: ['ui', 'core'] },
            { from: 'app', allow: ['app', 'ui', 'core'] },
            {
              from: 'module',
              allow: [
                'core',
                'ui',
                'app',
                ['module', { moduleName: '${from.moduleName}' }],
              ],
            },
            { from: 'host', allow: ['host', 'module', 'app', 'ui', 'core'] },
          ],
        },
      ],
    },
  },
);
