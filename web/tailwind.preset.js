/** Shared Tailwind aliases for the Webkit design tokens. */
const css = (name) => `var(--wk-${name})`;

const webkitTailwindPreset = {
  theme: {
    extend: {
      colors: {
        'wk-bg': css('bg'),
        'wk-surface': css('surface'),
        'wk-subtle': css('subtle'),
        'wk-fg': css('fg'),
        'wk-muted-fg': css('muted-fg'),
        'wk-border': css('border'),
        'wk-control-border': css('control-border'),
        'wk-primary': css('primary'),
        'wk-primary-fg': css('primary-fg'),
        'wk-primary-soft': css('primary-soft'),
        'wk-focus': css('focus'),
        'wk-success': css('success'),
        'wk-success-fg': css('success-fg'),
        'wk-success-soft': css('success-soft'),
        'wk-warning': css('warning'),
        'wk-warning-fg': css('warning-fg'),
        'wk-warning-soft': css('warning-soft'),
        'wk-danger': css('danger'),
        'wk-danger-fg': css('danger-fg'),
        'wk-danger-soft': css('danger-soft'),
        'wk-overlay': css('overlay'),
        'wk-skeleton': css('sk'),
      },
      spacing: {
        'wk-1': css('space-1'),
        'wk-2': css('space-2'),
        'wk-3': css('space-3'),
        'wk-4': css('space-4'),
        'wk-6': css('space-6'),
        'wk-8': css('space-8'),
        'wk-12': css('space-12'),
        'wk-16': css('space-16'),
      },
      width: {
        'wk-sidebar': css('sidebar-width'),
        'wk-sidebar-collapsed': css('sidebar-collapsed-width'),
      },
      height: {
        'wk-topbar': css('topbar-height'),
      },
      maxWidth: {
        'wk-page': css('page-max-width'),
      },
      fontFamily: {
        sans: [css('font-sans')],
        mono: [css('font-mono')],
      },
      fontSize: {
        'wk-xs': [css('text-xs'), { lineHeight: css('leading-tight') }],
        'wk-sm': [css('text-sm'), { lineHeight: css('leading-snug') }],
        'wk-base': [css('text-base'), { lineHeight: css('leading-normal') }],
        'wk-md': [css('text-md'), { lineHeight: css('leading-normal') }],
        'wk-lg': [css('text-lg'), { lineHeight: css('leading-relaxed') }],
        'wk-xl': [css('text-xl'), { lineHeight: css('leading-loose') }],
        'wk-2xl': [css('text-2xl'), { lineHeight: css('leading-loose') }],
        'wk-3xl': [css('text-3xl'), { lineHeight: css('leading-loose') }],
      },
      fontWeight: {
        'wk-normal': css('weight-normal'),
        'wk-medium': css('weight-medium'),
        'wk-semibold': css('weight-semibold'),
        'wk-bold': css('weight-bold'),
      },
      lineHeight: {
        'wk-tight': css('leading-tight'),
        'wk-snug': css('leading-snug'),
        'wk-normal': css('leading-normal'),
        'wk-relaxed': css('leading-relaxed'),
        'wk-loose': css('leading-loose'),
      },
      borderRadius: {
        'wk-sm': css('radius-sm'),
        'wk-md': css('radius-md'),
        'wk-lg': css('radius-lg'),
        'wk-pill': css('radius-pill'),
      },
      boxShadow: {
        'wk-sm': css('shadow-sm'),
        'wk-md': css('shadow-md'),
        'wk-lg': css('shadow-lg'),
      },
    },
  },
  plugins: [],
};

export default webkitTailwindPreset;
