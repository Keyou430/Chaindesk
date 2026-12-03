import getSystem from '@/utils/get-system'
const OS = getSystem()

// default theme setting (OmniProxy Modern Light)
export const defaultTheme = {
  primary_color: '#2563EB',
  secondary_color: '#0D9488',
  primary_text: '#0F172A',
  secondary_text: '#475569',
  info_color: '#0284C7',
  error_color: '#DC2626',
  warning_color: '#D97706',
  success_color: '#059669',
  background_color: '#F4F6FA',
  font_family: `"Segoe UI Variable Text", "Segoe UI", -apple-system, BlinkMacSystemFont, "Microsoft YaHei UI", "Microsoft YaHei", Roboto, "Helvetica Neue", Arial, sans-serif, "Apple Color Emoji"${
    OS === 'windows' ? ', twemoji mozilla' : ''
  }`,
}

// dark mode (OmniProxy Deep Slate)
export const defaultDarkTheme = {
  ...defaultTheme,
  primary_color: '#3B82F6',
  secondary_color: '#14B8A6',
  primary_text: '#F1F5F9',
  background_color: '#141720',
  secondary_text: '#94A3B8',
  info_color: '#38BDF8',
  error_color: '#F87171',
  warning_color: '#FBBF24',
  success_color: '#34D399',
}
