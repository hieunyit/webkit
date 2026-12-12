import React from 'react';
import type { Preview } from '@storybook/react-vite';
import { I18nextProvider } from 'react-i18next';
import { createWebkitI18n } from '@hieunyit/webkit-core';
import './storybook.css';

const i18n = createWebkitI18n('vi');

const preview: Preview = {
  globalTypes: {
    theme: {
      description: 'Giao diện sáng/tối',
      defaultValue: 'light',
      toolbar: { title: 'Theme', items: ['light', 'dark'], dynamicTitle: true },
    },
  },
  decorators: [
    (Story, ctx) => {
      const dark = ctx.globals.theme === 'dark';
      document.documentElement.classList.toggle('dark', dark);
      document.documentElement.dataset.theme = dark ? 'dark' : 'light';
      return (
        <I18nextProvider i18n={i18n}>
          <div style={{ background: 'var(--wk-bg)', color: 'var(--wk-fg)', padding: 24, minHeight: 80 }}>
            <Story />
          </div>
        </I18nextProvider>
      );
    },
  ],
  parameters: {
    layout: 'fullscreen',
    a11y: { test: 'error' },
    controls: { expanded: true },
  },
};
export default preview;
