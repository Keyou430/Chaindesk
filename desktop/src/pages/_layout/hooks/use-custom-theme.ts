import { alpha, createTheme, Theme as MuiTheme, Shadows } from '@mui/material'
import {
  getCurrentWebviewWindow,
  WebviewWindow,
} from '@tauri-apps/api/webviewWindow'
import { Theme as TauriOsTheme } from '@tauri-apps/api/window'
import { useEffect, useMemo } from 'react'

import { useVerge } from '@/hooks/use-verge'
import {
  ceramicSurfaces,
  defaultDarkTheme,
  defaultTheme,
  MONO_FONT_FAMILY,
  obsidianSurfaces,
} from '@/pages/_theme'
import { useSetThemeMode, useThemeMode } from '@/services/states'

const CSS_INJECTION_SCOPE_ROOT = '[data-css-injection-root]'
const CSS_INJECTION_SCOPE_LIMIT =
  ':is(.monaco-editor .view-lines, .monaco-editor .view-line, .monaco-editor .margin, .monaco-editor .margin-view-overlays, .monaco-editor .view-overlays, .monaco-editor [class^="mtk"], .monaco-editor [class*=" mtk"])'
const TOP_LEVEL_AT_RULES = [
  '@charset',
  '@import',
  '@namespace',
  '@font-face',
  '@keyframes',
  '@counter-style',
  '@page',
  '@property',
  '@font-feature-values',
  '@color-profile',
]
let cssScopeSupport: boolean | null = null

const canUseCssScope = () => {
  if (cssScopeSupport !== null) {
    return cssScopeSupport
  }
  try {
    const testStyle = document.createElement('style')
    testStyle.textContent = '@scope (:root) { }'
    document.head.appendChild(testStyle)
    cssScopeSupport = !!testStyle.sheet?.cssRules?.length
    document.head.removeChild(testStyle)
  } catch {
    cssScopeSupport = false
  }
  return cssScopeSupport
}

const wrapCssInjectionWithScope = (css?: string) => {
  if (!css?.trim()) {
    return ''
  }
  const lowerCss = css.toLowerCase()
  const hasTopLevelOnlyRule = TOP_LEVEL_AT_RULES.some((rule) =>
    lowerCss.includes(rule),
  )
  if (hasTopLevelOnlyRule) {
    return null
  }
  const scopeRoot = CSS_INJECTION_SCOPE_ROOT
  const scopeLimit = `${CSS_INJECTION_SCOPE_LIMIT} > *`
  const scopedBlock = `@scope (${scopeRoot}) to (${scopeLimit}) {
${css}
}`
  return scopedBlock
}

function buildShadows(isDark: boolean): Shadows {
  const s1 = isDark
    ? '0 2px 10px rgba(0, 0, 0, 0.35)'
    : '0 2px 10px rgba(17, 22, 29, 0.06)'
  const s2 = isDark
    ? '0 8px 24px rgba(0, 0, 0, 0.45)'
    : '0 8px 24px rgba(17, 22, 29, 0.1)'
  const s3 = isDark
    ? '0 14px 36px rgba(0, 0, 0, 0.56)'
    : '0 14px 36px rgba(17, 22, 29, 0.14)'
  return Array.from({ length: 25 }, (_, i) => {
    if (i === 0) return 'none'
    if (i <= 2) return s1
    if (i <= 6) return s2
    return s3
  }) as Shadows
}

/**
 * custom theme
 */
export const useCustomTheme = () => {
  const appWindow: WebviewWindow = useMemo(() => getCurrentWebviewWindow(), [])
  const { verge } = useVerge()
  const { theme_mode, theme_setting } = verge ?? {}
  const rawMode = useThemeMode()
  const mode = rawMode ?? 'dark'
  const setMode = useSetThemeMode()
  const userBackgroundImage = theme_setting?.background_image || ''
  const hasUserBackground = !!userBackgroundImage

  useEffect(() => {
    if (theme_mode === 'light' || theme_mode === 'dark') {
      setMode(theme_mode)
    } else if (theme_mode === undefined) {
      setMode('dark')
    }
  }, [theme_mode, setMode])

  useEffect(() => {
    if (theme_mode !== 'system') {
      return
    }

    let isMounted = true

    const timerId = setTimeout(() => {
      if (!isMounted) return
      appWindow
        .theme()
        .then((systemTheme) => {
          if (isMounted && systemTheme) {
            setMode(systemTheme)
          }
        })
        .catch((err) => {
          console.error('Failed to get initial system theme:', err)
        })
    }, 0)

    const unlistenPromise = appWindow.onThemeChanged(({ payload }) => {
      if (isMounted) {
        setMode(payload)
      }
    })

    return () => {
      isMounted = false
      clearTimeout(timerId)
      unlistenPromise
        .then((unlistenFn) => {
          if (typeof unlistenFn === 'function') {
            unlistenFn()
          }
        })
        .catch((err) => {
          console.error('Failed to unlisten from theme changes:', err)
        })
    }
  }, [theme_mode, appWindow, setMode])

  useEffect(() => {
    if (theme_mode === undefined) {
      return
    }

    if (theme_mode === 'system') {
      appWindow.setTheme(null).catch((err) => {
        console.error(
          'Failed to set window theme to follow system (setTheme(null)):',
          err,
        )
      })
    } else if (mode) {
      appWindow.setTheme(mode as TauriOsTheme).catch((err) => {
        console.error(`Failed to set window theme to ${mode}:`, err)
      })
    }
  }, [mode, appWindow, theme_mode])

  const theme = useMemo(() => {
    const setting = theme_setting || {}
    const isDark = mode !== 'light'
    const dt = isDark ? defaultDarkTheme : defaultTheme
    const surfaces = isDark ? obsidianSurfaces : ceramicSurfaces
    const shadows = buildShadows(isDark)
    let muiTheme: MuiTheme

    try {
      muiTheme = createTheme({
        breakpoints: {
          values: { xs: 0, sm: 650, md: 900, lg: 1200, xl: 1536 },
        },
        shape: {
          borderRadius: 10,
        },
        palette: {
          mode,
          primary: {
            main: setting.primary_color || dt.primary_color,
            contrastText: isDark ? '#061510' : '#FFFFFF',
          },
          secondary: {
            main: setting.secondary_color || dt.secondary_color,
            contrastText: '#FFFFFF',
          },
          info: { main: setting.info_color || dt.info_color },
          error: { main: setting.error_color || dt.error_color },
          warning: {
            main: setting.warning_color || dt.warning_color,
            contrastText: '#0B0E11',
          },
          success: {
            main: setting.success_color || dt.success_color,
            contrastText: isDark ? '#061510' : '#FFFFFF',
          },
          divider: surfaces.border,
          text: {
            primary: setting.primary_text || dt.primary_text,
            secondary: setting.secondary_text || dt.secondary_text,
          },
          background: {
            paper: surfaces.surface1,
            default: surfaces.canvas,
          },
        },
        shadows,
        typography: {
          fontFamily: setting.font_family
            ? `${setting.font_family}, ${dt.font_family}`
            : dt.font_family,
        },
        components: {
          MuiPaper: {
            styleOverrides: {
              root: {
                backgroundImage: 'none',
                borderColor: surfaces.border,
              },
            },
          },
          MuiButton: {
            styleOverrides: {
              root: {
                textTransform: 'none',
                fontWeight: 600,
                borderRadius: 8,
              },
            },
          },
          MuiChip: {
            styleOverrides: {
              root: {
                fontWeight: 600,
              },
            },
          },
          MuiOutlinedInput: {
            styleOverrides: {
              root: {
                borderRadius: 8,
                backgroundColor: isDark
                  ? alpha(surfaces.canvas, 0.55)
                  : surfaces.surface1,
                '& .MuiOutlinedInput-notchedOutline': {
                  borderColor: surfaces.borderStrong,
                },
                '&:hover .MuiOutlinedInput-notchedOutline': {
                  borderColor: alpha(
                    setting.primary_color || dt.primary_color,
                    0.55,
                  ),
                },
              },
            },
          },
          MuiDialog: {
            styleOverrides: {
              paper: {
                backgroundColor: surfaces.surface1,
                border: `1px solid ${surfaces.borderStrong}`,
                borderRadius: 12,
              },
            },
          },
          MuiPopover: {
            styleOverrides: {
              paper: {
                backgroundColor: surfaces.surface1,
                border: `1px solid ${surfaces.borderStrong}`,
                borderRadius: 10,
              },
            },
          },
          MuiTooltip: {
            styleOverrides: {
              tooltip: {
                backgroundColor: isDark ? surfaces.surface2 : '#1A212B',
                color: '#EEF2F6',
                border: `1px solid ${surfaces.borderStrong}`,
                fontSize: 12,
              },
            },
          },
          MuiAlert: {
            styleOverrides: {
              root: {
                borderRadius: 10,
                border: `1px solid ${surfaces.border}`,
              },
            },
          },
        },
      })
    } catch (e) {
      console.error('Error creating MUI theme, falling back to defaults:', e)
      muiTheme = createTheme({
        breakpoints: {
          values: { xs: 0, sm: 650, md: 900, lg: 1200, xl: 1536 },
        },
        palette: {
          mode,
          primary: { main: dt.primary_color },
          secondary: { main: dt.secondary_color },
          info: { main: dt.info_color },
          error: { main: dt.error_color },
          warning: { main: dt.warning_color },
          success: { main: dt.success_color },
          text: { primary: dt.primary_text, secondary: dt.secondary_text },
          background: {
            paper: surfaces.surface1,
            default: surfaces.canvas,
          },
        },
        typography: { fontFamily: dt.font_family },
      })
    }

    const rootEle = document.documentElement
    if (rootEle) {
      const selectColor = isDark
        ? alpha(muiTheme.palette.primary.main, 0.24)
        : alpha(muiTheme.palette.primary.main, 0.16)
      const scrollColor = isDark
        ? 'rgba(139, 152, 168, 0.28)'
        : 'rgba(17, 22, 29, 0.2)'
      rootEle.style.setProperty('--omni-canvas', surfaces.canvas)
      rootEle.style.setProperty('--omni-surface-1', surfaces.surface1)
      rootEle.style.setProperty('--omni-surface-2', surfaces.surface2)
      rootEle.style.setProperty('--omni-border', surfaces.border)
      rootEle.style.setProperty('--omni-border-strong', surfaces.borderStrong)
      rootEle.style.setProperty('--omni-accent-signal', surfaces.accentSignal)
      rootEle.style.setProperty('--omni-accent-exit', surfaces.accentExit)
      rootEle.style.setProperty('--omni-accent-xray', surfaces.accentXray)
      rootEle.style.setProperty('--omni-accent-danger', surfaces.accentDanger)
      rootEle.style.setProperty('--omni-mono-font', MONO_FONT_FAMILY)
      rootEle.style.setProperty(
        '--omni-inner-highlight',
        isDark ? 'rgba(255, 255, 255, 0.045)' : 'rgba(255, 255, 255, 0.8)',
      )
      rootEle.style.setProperty('--divider-color', surfaces.border)
      rootEle.style.setProperty('--background-color', surfaces.canvas)
      rootEle.style.setProperty('--selection-color', selectColor)
      rootEle.style.setProperty('--scroller-color', scrollColor)
      rootEle.style.setProperty('--primary-main', muiTheme.palette.primary.main)
      rootEle.style.setProperty(
        '--background-color-alpha',
        alpha(muiTheme.palette.primary.main, 0.12),
      )
      rootEle.style.setProperty('--window-border-color', surfaces.borderStrong)
      rootEle.style.setProperty('--scrollbar-bg', 'transparent')
      rootEle.style.setProperty('--scrollbar-thumb', scrollColor)
      rootEle.style.setProperty(
        '--user-background-image',
        hasUserBackground ? `url('${userBackgroundImage}')` : 'none',
      )
      rootEle.style.setProperty(
        '--background-blend-mode',
        setting.background_blend_mode || 'normal',
      )
      rootEle.style.setProperty(
        '--background-opacity',
        setting.background_opacity !== undefined
          ? String(setting.background_opacity)
          : '1',
      )
      rootEle.setAttribute('data-css-injection-root', 'true')
    }

    let styleElement = document.querySelector('style#verge-theme')
    if (!styleElement) {
      styleElement = document.createElement('style')
      styleElement.id = 'verge-theme'
      document.head.appendChild(styleElement!)
    }

    if (styleElement) {
      let scopedCss: string | null = null
      if (canUseCssScope() && setting.css_injection) {
        scopedCss = wrapCssInjectionWithScope(setting.css_injection)
      }
      const effectiveInjectedCss = scopedCss ?? setting.css_injection ?? ''
      const globalStyles = `
        ::-webkit-scrollbar {
          width: 6px;
          height: 6px;
          background-color: transparent;
        }
        ::-webkit-scrollbar-thumb {
          background-color: var(--scrollbar-thumb);
          border-radius: 999px;
        }
        ::-webkit-scrollbar-thumb:hover {
          background-color: ${isDark ? 'rgba(139, 152, 168, 0.48)' : 'rgba(17, 22, 29, 0.36)'};
        }

        body {
          font-family: ${dt.font_family};
          background-color: var(--omni-canvas);
          color: ${dt.primary_text};
          ${
            hasUserBackground
              ? `
            background-image: var(--user-background-image);
            background-size: cover;
            background-position: center;
            background-attachment: fixed;
            background-blend-mode: var(--background-blend-mode);
            opacity: var(--background-opacity);
          `
              : ''
          }
        }

        :focus-visible {
          outline: 2px solid var(--primary-main);
          outline-offset: 2px;
        }
      `

      styleElement.innerHTML = effectiveInjectedCss + globalStyles
    }

    return muiTheme
  }, [mode, theme_setting, userBackgroundImage, hasUserBackground])

  useEffect(() => {
    const id = setTimeout(() => {
      const dom = document.querySelector('#Gradient2')
      if (dom) {
        dom.innerHTML = `
        <stop offset="0%" stop-color="${theme.palette.primary.main}" />
        <stop offset="80%" stop-color="${theme.palette.primary.dark}" />
        <stop offset="100%" stop-color="${theme.palette.primary.dark}" />
        `
      }
    }, 0)
    return () => clearTimeout(id)
  }, [theme.palette.primary.main, theme.palette.primary.dark])

  return { theme }
}
