import animate from 'tailwindcss-animate'

/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  corePlugins: {
    // 关闭 preflight，避免覆盖 Ant Design 的基础样式
    preflight: false,
  },
  theme: {
    extend: {
      colors: {
        brand: {
          50: '#eff6ff',
          100: '#dbeafe',
          500: '#2563eb',
          600: '#1e40af',
          700: '#1e3a8a',
        },
        ink: {
          900: '#0f172a',
          700: '#334155',
          500: '#475569',
          300: '#cbd5e1',
        },
        surface: '#f8fafc',
        accent: '#f59e0b',
      },
      fontFamily: {
        sans: ['"Fira Sans"', '-apple-system', 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', 'sans-serif'],
        mono: ['"Fira Code"', 'ui-monospace', 'SFMono-Regular', 'Consolas', 'monospace'],
      },
    },
  },
  plugins: [animate],
}
