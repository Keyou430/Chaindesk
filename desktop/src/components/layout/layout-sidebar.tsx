import { DragDropProvider, KeyboardSensor, PointerSensor } from '@dnd-kit/react'
import MenuOpenRoundedIcon from '@mui/icons-material/MenuOpenRounded'
import MenuRoundedIcon from '@mui/icons-material/MenuRounded'
import ViewCompactRoundedIcon from '@mui/icons-material/ViewCompactRounded'
import {
  Box,
  Divider,
  IconButton,
  List,
  Menu,
  MenuItem,
  Stack,
  SvgIcon,
  Tooltip,
  Typography,
} from '@mui/material'
import { alpha, useTheme } from '@mui/material/styles'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import OmniProxyMark from '@/assets/image/omniproxy-mark.svg?react'
import { useVerge } from '@/hooks/use-verge'
import { useNavMenuOrder } from '@/pages/_layout/hooks'
import { navItems } from '@/pages/_navigation'
import getSystem from '@/utils/get-system'
import {
  readMinimalNavPreference,
  subscribeMinimalNavPreference,
  writeMinimalNavPreference,
} from '@/utils/nav-preferences'

import { SortableItem } from '../base'

import { LayoutItem } from './layout-item'

type MenuContextPosition = { top: number; left: number }

interface LayoutSidebarProps {
  isDark: boolean
  isCollapsed: boolean
}

const SENSORS = [PointerSensor, KeyboardSensor]
const IS_WINDOWS = getSystem() === 'windows'
const PRIMARY_CONSOLE_PATHS = IS_WINDOWS
  ? new Set(['/', '/shield', '/lab', '/settings'])
  : new Set(['/', '/connections', '/rules', '/logs'])
const PORTABLE_LEGACY_PATHS = new Set([
  '/proxies',
  '/profile',
  '/connections',
  '/rules',
  '/logs',
  '/unlock',
])
const PORTABLE_NAV_LABELS: Record<string, string> = {
  '/': '链路台',
  '/shield': '观测与体检',
  '/lab': '工程室',
  '/settings': '偏好设置',
}

export const LayoutSidebar = ({ isCollapsed }: LayoutSidebarProps) => {
  const theme = useTheme()
  const { t } = useTranslation()
  const { verge, mutateVerge, patchVerge } = useVerge()
  const [menuUnlocked, setMenuUnlocked] = useState(false)
  const [minimalNav, setMinimalNav] = useState<boolean>(
    readMinimalNavPreference,
  )
  const [menuContextPosition, setMenuContextPosition] =
    useState<MenuContextPosition | null>(null)

  useEffect(() => subscribeMinimalNavPreference(setMinimalNav), [])

  const handleMenuOrderOptimisticUpdate = useCallback(
    (order: string[]) => {
      mutateVerge(
        (prev) => (prev ? { ...prev, menu_order: order } : prev),
        false,
      )
    },
    [mutateVerge],
  )

  const handleMenuOrderPersist = useCallback(
    (order: string[]) => patchVerge({ menu_order: order }),
    [patchVerge],
  )

  const effectiveStoredOrder =
    IS_WINDOWS && !verge?.menu_order?.includes('/shield')
      ? undefined
      : verge?.menu_order

  const {
    menuOrder,
    navItemMap,
    handleMenuDragEnd,
    isDefaultOrder,
    resetMenuOrder,
  } = useNavMenuOrder({
    enabled: menuUnlocked,
    items: navItems,
    storedOrder: effectiveStoredOrder,
    onOptimisticUpdate: handleMenuOrderOptimisticUpdate,
    onPersist: handleMenuOrderPersist,
  })

  const handleMenuContextMenu = useCallback(
    (event: React.MouseEvent<HTMLElement>) => {
      event.preventDefault()
      event.stopPropagation()
      setMenuContextPosition({ top: event.clientY, left: event.clientX })
    },
    [],
  )

  const handleMenuContextClose = useCallback(() => {
    setMenuContextPosition(null)
  }, [])

  const handleResetMenuOrder = useCallback(() => {
    setMenuContextPosition(null)
    void resetMenuOrder()
  }, [resetMenuOrder])

  const handleUnlockMenu = useCallback(() => {
    setMenuUnlocked(true)
    setMenuContextPosition(null)
  }, [])

  const handleLockMenu = useCallback(() => {
    setMenuUnlocked(false)
    setMenuContextPosition(null)
  }, [])

  const handleToggleNavCollapsed = useCallback(() => {
    setMenuContextPosition(null)
    void patchVerge({ collapse_navbar: !isCollapsed })
  }, [isCollapsed, patchVerge])

  const visibleOrder = menuOrder.filter((path) => {
    if (IS_WINDOWS && minimalNav && PORTABLE_LEGACY_PATHS.has(path)) {
      return false
    }
    return navItemMap.has(path)
  })

  const primaryPaths = visibleOrder.filter((p) => PRIMARY_CONSOLE_PATHS.has(p))
  const secondaryPaths = visibleOrder.filter(
    (p) => !PRIMARY_CONSOLE_PATHS.has(p),
  )

  const renderNavItem = (path: string, index: number) => {
    const item = navItemMap.get(path)
    if (!item) return null
    const label =
      (IS_WINDOWS ? PORTABLE_NAV_LABELS[path] : undefined) ?? t(item.label)

    if (!menuUnlocked) {
      return (
        <LayoutItem key={item.path} to={item.path} icon={item.icon}>
          {label}
        </LayoutItem>
      )
    }

    return (
      <SortableItem key={item.path} id={item.path} index={index}>
        {(sortable) => (
          <LayoutItem to={item.path} icon={item.icon} sortable={sortable}>
            {label}
          </LayoutItem>
        )}
      </SortableItem>
    )
  }

  return (
    <div className="layout-content__left">
      {/* Slim Rail Header */}
      <div className="the-logo" data-tauri-drag-region="false">
        <Stack
          direction="row"
          spacing={1}
          data-tauri-drag-region="true"
          sx={{
            alignItems: 'center',
            minWidth: 0,
          }}
        >
          <SvgIcon
            component={OmniProxyMark}
            sx={{
              height: 28,
              width: 28,
              flexShrink: 0,
            }}
            inheritViewBox
          />
          {!isCollapsed && (
            <Typography
              component="span"
              noWrap
              sx={{
                fontSize: 15,
                fontWeight: 800,
                letterSpacing: '-0.02em',
              }}
            >
              OmniProxy
            </Typography>
          )}
        </Stack>

        {!isCollapsed && (
          <Tooltip title="收起为窄轨导航">
            <IconButton
              size="small"
              onClick={handleToggleNavCollapsed}
              sx={{ width: 26, height: 26, borderRadius: 1.5 }}
            >
              <MenuOpenRoundedIcon sx={{ fontSize: 16 }} />
            </IconButton>
          </Tooltip>
        )}
      </div>

      {isCollapsed && (
        <Box
          sx={{
            display: 'flex',
            justifyContent: 'center',
            pt: 0.75,
          }}
        >
          <Tooltip title="展开侧边导航" placement="right" arrow>
            <IconButton
              size="small"
              onClick={handleToggleNavCollapsed}
              sx={{
                width: 34,
                height: 26,
                borderRadius: 1.5,
                border: '1px solid',
                borderColor: 'divider',
              }}
            >
              <MenuRoundedIcon sx={{ fontSize: 15 }} />
            </IconButton>
          </Tooltip>
        </Box>
      )}

      {/* Edit navigation menu badge */}
      {menuUnlocked && !isCollapsed && (
        <Box
          sx={{
            px: 1.5,
            py: 0.5,
            mx: 1.25,
            mt: 1,
            borderRadius: 1.5,
            fontSize: 11,
            fontWeight: 600,
            textAlign: 'center',
            color: theme.palette.warning.contrastText,
            bgcolor: theme.palette.warning.main,
          }}
        >
          {t('layout.components.navigation.menu.reorderMode')}
        </Box>
      )}

      {/* Grouped Navigation Menu */}
      <List className="the-menu" onContextMenu={handleMenuContextMenu}>
        <DragDropProvider sensors={SENSORS} onDragEnd={handleMenuDragEnd}>
          {!isCollapsed && (
            <Typography
              variant="caption"
              color="text.secondary"
              sx={{
                display: 'block',
                px: 2.25,
                pb: 0.5,
                fontSize: 10,
                fontWeight: 700,
                letterSpacing: '0.08em',
                textTransform: 'uppercase',
              }}
            >
              主工作区
            </Typography>
          )}
          {primaryPaths.map((path, idx) => renderNavItem(path, idx))}

          {secondaryPaths.length > 0 && (
            <>
              <Divider sx={{ my: 1, mx: 1.5 }} />
              {!isCollapsed && (
                <Typography
                  variant="caption"
                  color="text.secondary"
                  sx={{
                    display: 'block',
                    px: 2.25,
                    pb: 0.5,
                    fontSize: 10,
                    fontWeight: 700,
                    letterSpacing: '0.08em',
                    textTransform: 'uppercase',
                  }}
                >
                  扩展工具
                </Typography>
              )}
              {secondaryPaths.map((path, idx) =>
                renderNavItem(path, primaryPaths.length + idx),
              )}
            </>
          )}
        </DragDropProvider>
      </List>

      {/* Context menu */}
      <Menu
        open={Boolean(menuContextPosition)}
        onClose={handleMenuContextClose}
        anchorReference="anchorPosition"
        anchorPosition={
          menuContextPosition
            ? {
                top: menuContextPosition.top,
                left: menuContextPosition.left,
              }
            : undefined
        }
        transitionDuration={200}
        slotProps={{
          list: {
            sx: { py: 0.5 },
          },
        }}
      >
        <MenuItem onClick={handleToggleNavCollapsed} dense>
          {isCollapsed
            ? t('layout.components.navigation.menu.expandNavBar')
            : t('layout.components.navigation.menu.collapseNavBar')}
        </MenuItem>
        {IS_WINDOWS && (
          <MenuItem
            onClick={() => {
              setMenuContextPosition(null)
              writeMinimalNavPreference(!minimalNav)
            }}
            dense
          >
            {minimalNav ? '显示全部导航入口' : '启用极简导航（隐藏旧页）'}
          </MenuItem>
        )}
        <MenuItem
          onClick={menuUnlocked ? handleLockMenu : handleUnlockMenu}
          dense
        >
          {menuUnlocked
            ? t('layout.components.navigation.menu.lock')
            : t('layout.components.navigation.menu.unlock')}
        </MenuItem>
        <MenuItem
          onClick={handleResetMenuOrder}
          dense
          disabled={isDefaultOrder}
        >
          {t('layout.components.navigation.menu.restoreDefaultOrder')}
        </MenuItem>
      </Menu>

      {/* Dual-Core Compact Rail Footer */}
      <div className="the-rail-footer">
        {isCollapsed ? (
          <Stack spacing={0.5} sx={{ alignItems: 'center' }}>
            {IS_WINDOWS && (
              <Tooltip
                title={minimalNav ? '极简导航已开启' : '点击隐藏旧版冗余入口'}
                placement="right"
                arrow
              >
                <IconButton
                  size="small"
                  color={minimalNav ? 'primary' : 'default'}
                  onClick={() => writeMinimalNavPreference(!minimalNav)}
                  sx={{ width: 32, height: 28, borderRadius: 1.5 }}
                >
                  <ViewCompactRoundedIcon sx={{ fontSize: 16 }} />
                </IconButton>
              </Tooltip>
            )}
            <Typography
              variant="caption"
              className="omni-mono"
              sx={{
                fontSize: 9.5,
                fontWeight: 700,
                color: 'primary.main',
                letterSpacing: '0.04em',
              }}
            >
              M·X
            </Typography>
          </Stack>
        ) : (
          <Box
            sx={{
              px: 1.25,
              py: 0.85,
              borderRadius: 2,
              border: '1px solid',
              borderColor: 'divider',
              bgcolor: alpha(theme.palette.primary.main, 0.06),
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
            }}
          >
            <Box sx={{ minWidth: 0 }}>
              <Typography
                variant="caption"
                className="omni-mono"
                sx={{
                  display: 'block',
                  fontSize: 10.5,
                  fontWeight: 700,
                  color: 'primary.main',
                }}
              >
                MIHOMO · XRAY
              </Typography>
              <Typography
                variant="caption"
                color="text.secondary"
                sx={{ fontSize: 10 }}
              >
                Dual-Core Console
              </Typography>
            </Box>
            {IS_WINDOWS && (
              <Tooltip title={minimalNav ? '极简导航：开' : '极简导航：关'}>
                <IconButton
                  size="small"
                  color={minimalNav ? 'primary' : 'default'}
                  onClick={() => writeMinimalNavPreference(!minimalNav)}
                  sx={{ width: 26, height: 26 }}
                >
                  <ViewCompactRoundedIcon sx={{ fontSize: 15 }} />
                </IconButton>
              </Tooltip>
            )}
          </Box>
        )}
      </div>
    </div>
  )
}
