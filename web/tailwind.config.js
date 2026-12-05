/** @type {import('tailwindcss').Config} */
const c = (v) => `hsl(var(--${v}) / <alpha-value>)`;

export default {
  darkMode: 'class',
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        frame: c('frame'),
        border: c('border'),
        'border-soft': c('border-soft'),
        input: c('input'),
        ring: c('ring'),
        background: c('background'),
        foreground: c('foreground'),
        body: c('body'),
        'muted-soft': c('muted-soft'),
        primary: {
          DEFAULT: c('primary'),
          active: c('primary-active'),
          foreground: c('primary-foreground'),
        },
        secondary: {
          DEFAULT: c('secondary'),
          foreground: c('secondary-foreground'),
        },
        muted: {
          DEFAULT: c('muted'),
          foreground: c('muted-foreground'),
        },
        accent: {
          DEFAULT: c('accent'),
          foreground: c('accent-foreground'),
        },
        card: {
          DEFAULT: c('card'),
          foreground: c('card-foreground'),
        },
        popover: {
          DEFAULT: c('popover'),
          foreground: c('popover-foreground'),
        },
        destructive: {
          DEFAULT: c('destructive'),
          foreground: c('destructive-foreground'),
        },
        success: c('success'),
        warning: c('warning'),
        teal: { DEFAULT: c('accent-teal') },
        amber: {
          DEFAULT: c('accent-amber'),
        },
        dark: {
          DEFAULT: c('surface-dark'),
          elevated: c('surface-dark-elevated'),
          soft: c('surface-dark-soft'),
          fg: c('on-dark'),
          'fg-soft': c('on-dark-soft'),
        },
      },
      fontFamily: {
        serif: [
          '"Tiempos Headline"',
          '"Cormorant Garamond"',
          '"EB Garamond"',
          '"Noto Serif SC"',
          '"Source Han Serif SC"',
          '"Songti SC"',
          'Georgia',
          'serif',
        ],
        sans: [
          'Inter',
          '-apple-system',
          'BlinkMacSystemFont',
          '"HarmonyOS Sans SC"',
          '"PingFang SC"',
          '"Microsoft YaHei UI"',
          '"Microsoft YaHei"',
          'sans-serif',
        ],
        mono: ['"JetBrains Mono"', '"Cascadia Mono"', 'ui-monospace', 'SFMono-Regular', 'Menlo', 'monospace'],
      },
      borderRadius: {
        xs: '4px',
        sm: '6px',
        md: '8px',
        lg: '12px',
        xl: '16px',
      },
      boxShadow: {
        soft: '0 1px 3px rgba(20, 20, 19, 0.08)',
      },
    },
  },
  plugins: [],
};
