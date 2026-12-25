import DnsRoundedIcon from '@mui/icons-material/DnsRounded'
import FolderOpenRoundedIcon from '@mui/icons-material/FolderOpenRounded'
import ReceiptLongRoundedIcon from '@mui/icons-material/ReceiptLongRounded'
import TuneRoundedIcon from '@mui/icons-material/TuneRounded'
import {
  Alert,
  Button,
  Chip,
  MenuItem,
  Paper,
  Select,
  Stack,
  Switch,
  Typography,
} from '@mui/material'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { LogLevel } from 'tauri-plugin-mihomo-api'

import { BasePage, type DialogRef } from '@/components/base'
import { ClashPortViewer } from '@/components/setting/mods/clash-port-viewer'
import { GuardState } from '@/components/setting/mods/guard-state'
import { SettingItem, SettingList } from '@/components/setting/mods/setting-comp'
import { ThemeModeSwitch } from '@/components/setting/mods/theme-mode-switch'
import { useClash } from '@/hooks/use-clash'
import { useDisplayedMixedPort } from '@/hooks/use-displayed-mixed-port'
import { useVerge } from '@/hooks/use-verge'
import {
  omniWinFlushDns,
  openAppDir,
  openLogsDir,
} from '@/services/cmds'
import { supportedLanguages } from '@/services/i18n'
import { showNotice } from '@/services/notice-service'
import {
  readMinimalNavPreference,
  subscribeMinimalNavPreference,
  writeMinimalNavPreference,
} from '@/utils/nav-preferences'

const languageOptions = supportedLanguages.map((code) => {
  const labels: Record<string, string> = {
    en: 'English',
    ru: 'Русский',
    zh: '简体中文',
    zhtw: '繁體中文',
    jp: '日本語',
    ko: '한국어',
    de: 'Deutsch',
    es: 'Español',
    pt: 'Português',
    tr: 'Türkçe',
    id: 'Bahasa Indonesia',
    fa: 'فارسی',
    ar: 'العربية',
    tt: 'Татар',
  }
  return { code, label: labels[code] || code }
})

const PortableSettingsPage = () => {
  const { t } = useTranslation()
  const { verge, patchVerge, mutateVerge } = useVerge()
  const { clash, version, patchClash, mutateClash } = useClash()
  const displayedMixedPort = useDisplayedMixedPort()
  const portDialogRef = useRef<DialogRef>(null)
  const [minimalNav, setMinimalNav] = useState<boolean>(
    readMinimalNavPreference,
  )

  useEffect(() => subscribeMinimalNavPreference(setMinimalNav), [])

  const onError = (err: Error) => showNotice.error(err)
  const onChangeVerge = (patch: Partial<IVergeConfig>) => {
    mutateVerge({ ...verge, ...patch }, false)
  }
  const onChangeClash = (patch: Partial<IConfigData>) => {
    mutateClash((old) => ({ ...old!, ...patch }), false)
  }

  const logLevel = (clash?.['log-level'] as LogLevel | undefined) ?? 'info'
  const unifiedDelay = Boolean(clash?.['unified-delay'])

  return (
    <BasePage title="系统与内核设置">
      <ClashPortViewer ref={portDialogRef} />
      <Stack spacing={2} sx={{ pb: 4 }}>
        <SettingList title="界面与交互偏好">
          <SettingItem
            label={t('settings.components.verge.basic.fields.language')}
          >
            <GuardState
              value={verge?.language ?? 'zh'}
              onCatch={onError}
              onFormat={(e: any) => e.target.value}
              onChange={(v) => onChangeVerge({ language: v })}
              onGuard={(v) => patchVerge({ language: v })}
            >
              <Select
                size="small"
                sx={{ width: 140, '> div': { py: '7.5px' } }}
              >
                {languageOptions.map(({ code, label }) => (
                  <MenuItem key={code} value={code}>
                    {label}
                  </MenuItem>
                ))}
              </Select>
            </GuardState>
          </SettingItem>

          <SettingItem
            label={t('settings.components.verge.basic.fields.themeMode')}
          >
            <GuardState
              value={verge?.theme_mode ?? 'dark'}
              onCatch={onError}
              onChange={(v) => onChangeVerge({ theme_mode: v })}
              onGuard={(v) => patchVerge({ theme_mode: v })}
            >
              <ThemeModeSwitch />
            </GuardState>
          </SettingItem>

          <SettingItem label="折叠为窄轨导航栏">
            <Switch
              size="small"
              checked={verge?.collapse_navbar ?? true}
              onChange={(_, checked) => {
                onChangeVerge({ collapse_navbar: checked })
                void patchVerge({ collapse_navbar: checked }).catch(onError)
              }}
            />
          </SettingItem>

          <SettingItem
            label="极简侧栏模式"
            secondary="隐藏旧版“代理 / 订阅 / 解锁”独立页面，所有高频操作聚焦在光学链路控制台"
          >
            <Switch
              size="small"
              checked={minimalNav}
              onChange={(_, checked) => writeMinimalNavPreference(checked)}
            />
          </SettingItem>

          <SettingItem
            label={t('settings.components.verge.basic.fields.trayClickEvent')}
          >
            <GuardState
              value={verge?.tray_event ?? 'main_window'}
              onCatch={onError}
              onFormat={(e: any) => e.target.value}
              onChange={(v) => onChangeVerge({ tray_event: v })}
              onGuard={(v) => patchVerge({ tray_event: v })}
            >
              <Select
                size="small"
                sx={{ width: 150, '> div': { py: '7.5px' } }}
              >
                <MenuItem value="main_window">显示/隐藏主窗口</MenuItem>
                <MenuItem value="tray_menu">打开托盘菜单</MenuItem>
                <MenuItem value="system_proxy">切换系统代理</MenuItem>
              </Select>
            </GuardState>
          </SettingItem>
        </SettingList>

        <SettingList title="双核引擎与端口配置">
          <SettingItem label="内置双核引擎">
            <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
              <Chip
                size="small"
                color="primary"
                variant="outlined"
                className="omni-mono"
                label={`Mihomo ${version || 'v1.19.33'}`}
              />
              <Chip
                size="small"
                color="secondary"
                variant="outlined"
                className="omni-mono"
                label="Xray-core v26.11.9"
              />
            </Stack>
          </SettingItem>

          <SettingItem label="本地混合代理监听端口 (HTTP + SOCKS5)">
            <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
              <Typography
                variant="body2"
                className="omni-mono"
                sx={{ fontWeight: 700 }}
              >
                127.0.0.1:{displayedMixedPort}
              </Typography>
              <Button
                size="small"
                variant="outlined"
                startIcon={<TuneRoundedIcon fontSize="small" />}
                onClick={() => portDialogRef.current?.open()}
              >
                修改端口
              </Button>
            </Stack>
          </SettingItem>

          <SettingItem label="统一延迟计算 (Unified Delay)">
            <Switch
              size="small"
              checked={unifiedDelay}
              onChange={(_, checked) => {
                onChangeClash({ 'unified-delay': checked })
                void patchClash({ 'unified-delay': checked }).catch(onError)
              }}
            />
          </SettingItem>

          <SettingItem label="内核日志级别">
            <Select
              size="small"
              value={logLevel}
              onChange={(e) => {
                const next = e.target.value as LogLevel
                onChangeClash({ 'log-level': next })
                void patchClash({ 'log-level': next }).catch(onError)
              }}
              sx={{ width: 130, '> div': { py: '7.5px' } }}
            >
              <MenuItem value="info">Info</MenuItem>
              <MenuItem value="warning">Warning</MenuItem>
              <MenuItem value="error">Error</MenuItem>
              <MenuItem value="debug">Debug</MenuItem>
              <MenuItem value="silent">Silent</MenuItem>
            </Select>
          </SettingItem>
        </SettingList>

        <Paper
          elevation={0}
          sx={{
            p: 2,
            borderRadius: 2.5,
            border: '1px solid',
            borderColor: 'divider',
          }}
        >
          <Stack spacing={1.5}>
            <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
              便携数据目录与系统诊断工具
            </Typography>
            <Stack direction="row" spacing={1.25} sx={{ flexWrap: 'wrap', rowGap: 1 }}>
              <Button
                size="small"
                variant="outlined"
                startIcon={<FolderOpenRoundedIcon />}
                onClick={() => void openAppDir()}
              >
                打开便携配置目录 (data)
              </Button>
              <Button
                size="small"
                variant="outlined"
                startIcon={<ReceiptLongRoundedIcon />}
                onClick={() => void openLogsDir()}
              >
                打开运行日志目录 (logs)
              </Button>
              <Button
                size="small"
                variant="contained"
                color="secondary"
                disableElevation
                startIcon={<DnsRoundedIcon />}
                onClick={() => {
                  void omniWinFlushDns()
                    .then(() =>
                      showNotice.success('已秒级清空 Windows DNS 解析缓存'),
                    )
                    .catch(onError)
                }}
              >
                秒刷系统 DNS 缓存
              </Button>
            </Stack>
          </Stack>
        </Paper>

        <Alert severity="info">
          OmniProxy 便携版将所有配置、订阅与运行日志自包含存储于程序同级{' '}
          <code>data/</code> 目录中，内置看门狗守护进程在异常退出时自动恢复系统代理，零注册表残留。
        </Alert>
      </Stack>
    </BasePage>
  )
}

export default PortableSettingsPage
