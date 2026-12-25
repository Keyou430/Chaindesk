import getSystem from '@/utils/get-system'

const OS = getSystem()

export const MONO_FONT_FAMILY =
  '"JetBrains Mono", "Cascadia Mono", "Cascadia Code", Consolas, ui-monospace, SFMono-Regular, Menlo, monospace'

export const obsidianSurfaces = {
  canvas: '#0B0E11',
  surface1: '#12161C',
  surface2: '#1A212B',
  border: 'rgba(255, 255, 255, 0.08)',
  borderStrong: 'rgba(255, 255, 255, 0.14)',
  accentSignal: '#10D9A0',
  accentExit: '#F5A524',
  accentXray: '#8B7CF6',
  accentDanger: '#F25C66',
} as const

export const ceramicSurfaces = {
  canvas: '#F3F4F0',
  surface1: '#FFFFFF',
  surface2: '#EAECE6',
  border: 'rgba(17, 22, 29, 0.09)',
  borderStrong: 'rgba(17, 22, 29, 0.16)',
  accentSignal: '#0A8A68',
  accentExit: '#C67600',
  accentXray: '#5B4CE6',
  accentDanger: '#D93848',
} as const

// Light mode (Lab Ceramic)
export const defaultTheme = {
  primary_color: '#0A8A68',
  secondary_color: '#5B4CE6',
  primary_text: '#11161D',
  secondary_text: '#5A6574',
  info_color: '#0284C7',
  error_color: '#D93848',
  warning_color: '#C67600',
  success_color: '#0A8A68',
  background_color: ceramicSurfaces.canvas,
  font_family: `"Segoe UI Variable Text", "Segoe UI", -apple-system, BlinkMacSystemFont, "Microsoft YaHei UI", "Microsoft YaHei", Roboto, "Helvetica Neue", Arial, sans-serif, "Apple Color Emoji"${
    OS === 'windows' ? ', twemoji mozilla' : ''
  }`,
}

// Dark mode (Obsidian Rack — default precision instrument console)
export const defaultDarkTheme = {
  ...defaultTheme,
  primary_color: '#10D9A0',
  secondary_color: '#8B7CF6',
  primary_text: '#EEF2F6',
  secondary_text: '#8B98A8',
  info_color: '#38BDF8',
  error_color: '#F25C66',
  warning_color: '#F5A524',
  success_color: '#10D9A0',
  background_color: obsidianSurfaces.canvas,
}
