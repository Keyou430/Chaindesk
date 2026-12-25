import ArrowDownwardRoundedIcon from '@mui/icons-material/ArrowDownwardRounded'
import ArrowUpwardRoundedIcon from '@mui/icons-material/ArrowUpwardRounded'
import DarkModeRoundedIcon from '@mui/icons-material/DarkModeRounded'
import LightModeRoundedIcon from '@mui/icons-material/LightModeRounded'
import PowerSettingsNewRoundedIcon from '@mui/icons-material/PowerSettingsNewRounded'
import {
  Box,
  Button,
  Chip,
  Divider,
  IconButton,
  Stack,
  Tooltip,
  Typography,
} from '@mui/material'
import { alpha, useTheme } from '@mui/material/styles'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router'

import { patchStudioStore } from '@/components/omni-studio/studio-store'
import { useTrafficData } from '@/hooks/use-traffic-data'
import { useVerge } from '@/hooks/use-verge'
import { useVisibility } from '@/hooks/use-visibility'
import { navItems } from '@/pages/_navigation'
import { omniDisconnectSession } from '@/services/cmds'
import { showNotice } from '@/services/notice-service'
import { useThemeMode } from '@/services/states'
import { useAppReads, useOmniSession } from '@/store/app-store-context'
import parseTraffic from '@/utils/parse-traffic'

import { WindowControls } from './window-controller'

interface LayoutTopbarProps {
  isCollapsed: boolean
  showWindowControls: boolean
}

export const LayoutTopbar = ({
  isCollapsed,
  showWindowControls,
}: LayoutTopbarProps) => {
  const theme = useTheme()
  const { t } = useTranslation()
  const location = useLocation()
  const navigate = useNavigate()
  const mode = useThemeMode() ?? 'dark'
  const isDark = mode !== 'light'
  const { patchVerge } = useVerge()
  const pageVisible = useVisibility()
  const sessionReads = useAppReads()
  const sessionStatus = useOmniSession() ?? {
    phase: 'disconnected',
    revision: 0,
  }
  const [disconnecting, setDisconnecting] = useState(false)

  const {
    response: { data: traffic },
  } = useTrafficData({ enabled: pageVisible })

  const [up, upUnit] = parseTraffic(traffic?.up || 0)
  const [down, downUnit] = parseTraffic(traffic?.down || 0)

  const isConnected = sessionStatus.phase === 'connected'
  const isBusy =
    sessionStatus.phase === 'connecting' || sessionStatus.phase === 'probing'

  const statusColor = isConnected
    ? theme.palette.success.main
    : isBusy
      ? theme.palette.warning.main
      : theme.palette.text.disabled

  const PORTABLE_TOPBAR_LABELS: Record<string, string> = {
    '/': '光学链路台 · Optical Bay',
    '/shield': '观测与防泄漏体检 · Shield & Live',
    '/lab': '双核工程室 · Core Lab',
    '/settings': '偏好设置',
  }
  const activeNav = navItems.find((item) => item.path === location.pathname)
  const routeLabel =
    PORTABLE_TOPBAR_LABELS[location.pathname] ??
    (activeNav ? t(activeNav.label) : 'OmniProxy')

  const handleToggleTheme = () => {
    const nextMode = isDark ? 'light' : 'dark'
    void patchVerge({ theme_mode: nextMode }).catch((err) => {
      showNotice.error(err)
    })
  }

  const handleQuickDisconnect = async () => {
    setDisconnecting(true)
    try {
      const snap = await omniDisconnectSession()
      sessionReads.acceptOmniSession(snap)
      patchStudioStore({ committedSession: null })
      showNotice.success('已断开双核会话并恢复系统代理')
    } catch (err) {
      showNotice.error(err)
    } finally {
      setDisconnecting(false)
    }
  }

  return (
    <Box className="omni-topbar" data-tauri-drag-region="true">
      {/* Left Brand + Route Context */}
      <Stack
        direction="row"
        spacing={1.25}
        data-tauri-drag-region="true"
        sx={{ alignItems: 'center', minWidth: 0 }}
      >
        {isCollapsed && (
          <Stack
            direction="row"
            spacing={0.75}
            data-tauri-drag-region="true"
            sx={{ alignItems: 'center' }}
          >
            <Typography
              variant="subtitle2"
              sx={{ fontWeight: 800, letterSpacing: '-0.02em' }}
            >
              OmniProxy
            </Typography>
            <Chip
              size="small"
              label="DUAL-CORE"
              className="omni-mono"
              sx={{
                height: 18,
                fontSize: 10,
                bgcolor: alpha(theme.palette.primary.main, 0.14),
                color: theme.palette.primary.main,
                border: `1px solid ${alpha(theme.palette.primary.main, 0.35)}`,
              }}
            />
            <Divider orientation="vertical" flexItem sx={{ my: 0.5 }} />
          </Stack>
        )}

        <Typography
          variant="caption"
          color="text.secondary"
          data-tauri-drag-region="true"
          noWrap
          sx={{ fontWeight: 600, letterSpacing: '0.02em' }}
        >
          {routeLabel}
        </Typography>
      </Stack>

      {/* Right Telemetry Capsule & Controls */}
      <Stack
        direction="row"
        spacing={1}
        data-tauri-drag-region="false"
        sx={{ alignItems: 'center', flexShrink: 0 }}
      >
        <Box
          onClick={() => void navigate('/')}
          sx={{
            display: 'flex',
            alignItems: 'center',
            gap: 1,
            px: 1.25,
            py: 0.45,
            borderRadius: 999,
            cursor: 'pointer',
            border: '1px solid',
            borderColor: isConnected
              ? alpha(theme.palette.success.main, 0.4)
              : 'divider',
            bgcolor: isConnected
              ? alpha(theme.palette.success.main, isDark ? 0.12 : 0.08)
              : alpha(theme.palette.action.hover, 0.25),
            transition: 'border-color 0.15s ease, background-color 0.15s ease',
            '&:hover': {
              borderColor: alpha(theme.palette.primary.main, 0.55),
            },
          }}
        >
          <Box
            sx={{
              width: 7,
              height: 7,
              borderRadius: '50%',
              bgcolor: statusColor,
              boxShadow: isConnected
                ? `0 0 0 3px ${alpha(statusColor, 0.25)}`
                : 'none',
              flexShrink: 0,
            }}
          />
          <Typography
            variant="caption"
            sx={{ fontWeight: 700, color: 'text.primary' }}
          >
            {isConnected ? '已接管' : isBusy ? '连接中' : '待机'}
          </Typography>
          {isConnected && sessionStatus.observedIpv4 && (
            <Typography
              variant="caption"
              className="omni-mono"
              sx={{ color: 'success.main', fontWeight: 700 }}
            >
              {sessionStatus.observedIpv4}
            </Typography>
          )}

          <Divider orientation="vertical" flexItem sx={{ my: 0.2 }} />

          <Stack
            direction="row"
            spacing={0.75}
            className="omni-mono"
            sx={{ alignItems: 'center', fontSize: 11 }}
          >
            <Stack
              direction="row"
              spacing={0.25}
              sx={{ alignItems: 'center', color: 'secondary.main' }}
            >
              <ArrowUpwardRoundedIcon sx={{ fontSize: 13 }} />
              <Box component="span" sx={{ minWidth: 48, textAlign: 'right' }}>
                {up}
                {upUnit}
              </Box>
            </Stack>
            <Stack
              direction="row"
              spacing={0.25}
              sx={{ alignItems: 'center', color: 'primary.main' }}
            >
              <ArrowDownwardRoundedIcon sx={{ fontSize: 13 }} />
              <Box component="span" sx={{ minWidth: 48, textAlign: 'right' }}>
                {down}
                {downUnit}
              </Box>
            </Stack>
          </Stack>
        </Box>

        {isConnected && (
          <Tooltip title="一键断开连接">
            <Button
              size="small"
              color="error"
              variant="outlined"
              disabled={disconnecting}
              startIcon={<PowerSettingsNewRoundedIcon sx={{ fontSize: 14 }} />}
              onClick={() => void handleQuickDisconnect()}
              sx={{
                py: 0.25,
                px: 1,
                minHeight: 26,
                fontSize: 11.5,
                borderRadius: 999,
              }}
            >
              断开
            </Button>
          </Tooltip>
        )}

        <Tooltip
          title={
            isDark
              ? '切换为实验室陶瓷浅色 (Lab Ceramic)'
              : '切换为暗曜机柜深色 (Obsidian Rack)'
          }
        >
          <IconButton
            size="small"
            onClick={handleToggleTheme}
            sx={{
              width: 28,
              height: 28,
              border: '1px solid',
              borderColor: 'divider',
              borderRadius: 1.5,
            }}
          >
            {isDark ? (
              <LightModeRoundedIcon sx={{ fontSize: 15 }} />
            ) : (
              <DarkModeRoundedIcon sx={{ fontSize: 15 }} />
            )}
          </IconButton>
        </Tooltip>

        {showWindowControls && (
          <>
            <Divider orientation="vertical" flexItem sx={{ my: 0.75 }} />
            <WindowControls />
          </>
        )}
      </Stack>
    </Box>
  )
}
