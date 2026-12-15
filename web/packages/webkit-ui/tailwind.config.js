import webkitTailwindPreset from '../../tailwind.preset.js';

/** Cấu hình Tailwind dùng riêng cho Storybook của webkit-ui. */
export default {
  darkMode: 'class',
  presets: [webkitTailwindPreset],
  content: ['./src/**/*.{ts,tsx}', './.storybook/**/*.{ts,tsx}'],
  theme: {
    extend: {
      fontFamily: {
        sans: ['var(--wk-font-sans)'],
        mono: ['var(--wk-font-mono)'],
      },
    },
  },
  plugins: [],
};
