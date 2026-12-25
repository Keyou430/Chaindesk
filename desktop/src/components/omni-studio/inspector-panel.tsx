import BoltRoundedIcon from '@mui/icons-material/BoltRounded'
import ExpandMoreRoundedIcon from '@mui/icons-material/ExpandMoreRounded'
import PublicRoundedIcon from '@mui/icons-material/PublicRounded'
import RadarRoundedIcon from '@mui/icons-material/RadarRounded'
import ScienceRoundedIcon from '@mui/icons-material/ScienceRounded'
import ShieldRoundedIcon from '@mui/icons-material/ShieldRounded'
import WifiTetheringRoundedIcon from '@mui/icons-material/WifiTetheringRounded'
import {
  Accordion,
  AccordionDetails,
  AccordionSummary,
  Box,
  Button,
  Chip,
  Collapse,
  Paper,
  Stack,
  Switch,
  TextField,
  Typography,
} from '@mui/material'
import { alpha, useTheme } from '@mui/material/styles'

import type {
  OmniSavedExitProfile,
  OmniTunServiceStatus,
} from '@/services/bindings'

import type { OpticalSlotKey, ShieldGear } from './helpers'

interface InspectorPanelProps {
  activeSlot: OpticalSlotKey
  topology: 'single' | 'chain'
  shieldGear: ShieldGear
  chainGuideMode: 'static_exit' | 'multi_node'
  onChainGuideModeChange: (mode: 'static_exit' | 'multi_node') => void
  onSelectShieldGear: (gear: Exclude<ShieldGear, 'custom'>) => void
  savedExits: OmniSavedExitProfile[]
  activeSavedExitId: string | null
  quickExitPaste: string
  showManualExitForm: boolean
  exitLabel: string
  exitHost: string
  exitPort: string
  exitUsername: string
  exitPassword: string
  expectedIpv4: string
  onQuickExitPasteChange: (v: string) => void
  onSmartParseExit: () => void
  onToggleManualExitForm: () => void
  onExitLabelChange: (v: string) => void
  onExitHostChange: (v: string) => void
  onExitPortChange: (v: string) => void
  onExitUsernameChange: (v: string) => void
  onExitPasswordChange: (v: string) => void
  onExpectedIpv4Change: (v: string) => void
  onSelectSavedExit: (item: OmniSavedExitProfile) => void
  onDeleteSavedExit: (id: string) => void
  onSaveCurrentExit: () => void
  onClearExitForm: () => void
  enableSystemProxy: boolean
  enableTunMode: boolean
  enableUdp: boolean
  blockQuic: boolean
  enableFragment: boolean
  allowInsecureTls: boolean
  onToggleSystemProxy: (checked: boolean) => void
  onToggleTunMode: (checked: boolean) => void
  onToggleUdp: (checked: boolean) => void
  onToggleBlockQuic: (checked: boolean) => void
  onToggleFragment: (checked: boolean) => void
  onToggleAllowInsecureTls: (checked: boolean) => void
  onNavigateShield: () => void
  onNavigateLab: () => void
  tunServiceStatus?: OmniTunServiceStatus | null
  tunServiceBusy?: boolean
  onInstallTunService?: () => void
}

const GEAR_CARDS: readonly {
  key: Exclude<ShieldGear, 'custom'>
  title: string
  badge: string
  desc: string
  icon: typeof BoltRoundedIcon
}[] = [
  {
    key: 'speed',
    title: '日常高速档',
    badge: 'SPEED',
    desc: '系统代理 + 国内直连智能分流 + 允许 UDP，适合网页浏览、视频与日常办公',
    icon: BoltRoundedIcon,
  },
  {
    key: 'stealth',
    title: 'AI / 纯净风控档',
    badge: 'SHIELD',
    desc: '阻断 QUIC/853 + 禁用 UDP 防 WebRTC 侧漏，适合 Claude / ChatGPT / 跨境账号防封',
    icon: ShieldRoundedIcon,
  },
  {
    key: 'tun',
    title: '全机虚拟网卡档',
    badge: 'L3 TUN',
    desc: 'Wintun 全局接管 + Fake-IP + 双核进程直连防回环（支持免管理员后台服务）',
    icon: WifiTetheringRoundedIcon,
  },
]

export const InspectorPanel = ({
  activeSlot,
  topology,
  shieldGear,
  chainGuideMode,
  onChainGuideModeChange,
  onSelectShieldGear,
  savedExits,
  activeSavedExitId,
  quickExitPaste,
  showManualExitForm,
  exitLabel,
  exitHost,
  exitPort,
  exitUsername,
  exitPassword,
  expectedIpv4,
  onQuickExitPasteChange,
  onSmartParseExit,
  onToggleManualExitForm,
  onExitLabelChange,
  onExitHostChange,
  onExitPortChange,
  onExitUsernameChange,
  onExitPasswordChange,
  onExpectedIpv4Change,
  onSelectSavedExit,
  onDeleteSavedExit,
  onSaveCurrentExit,
  onClearExitForm,
  enableSystemProxy,
  enableTunMode,
  enableUdp,
  blockQuic,
  enableFragment,
  allowInsecureTls,
  onToggleSystemProxy,
  onToggleTunMode,
  onToggleUdp,
  onToggleBlockQuic,
  onToggleFragment,
  onToggleAllowInsecureTls,
  onNavigateShield,
  onNavigateLab,
  tunServiceStatus,
  tunServiceBusy = false,
  onInstallTunService,
}: InspectorPanelProps) => {
  const theme = useTheme()
  const isDark = theme.palette.mode !== 'light'

  return (
    <Stack
      spacing={2}
      sx={{
        position: { lg: 'sticky' },
        top: { lg: 0 },
      }}
    >
      {/* Chain Mode ONLY: #2 Clean Residential Exit Vault */}
      {topology === 'chain' && (
        <Paper
          elevation={0}
          sx={{
            p: 2,
            borderRadius: 2.5,
            border: activeSlot === 'hop2' ? '1.5px solid' : '1px solid',
            borderColor:
              activeSlot === 'hop2'
                ? theme.palette.warning.main
                : alpha(theme.palette.warning.main, 0.4),
            bgcolor: alpha(theme.palette.warning.main, isDark ? 0.06 : 0.03),
          }}
        >
          <Stack spacing={1.5}>
            <Stack
              direction="row"
              spacing={1}
              sx={{
                justifyContent: 'space-between',
                alignItems: 'center',
                flexWrap: 'wrap',
                rowGap: 0.75,
              }}
            >
              <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                <PublicRoundedIcon color="warning" fontSize="small" />
                <Box>
                  <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                    #2 纯净落地保险箱
                  </Typography>
                  <Typography variant="caption" color="text.secondary">
                    DPAPI 硬件加密保存静态住宅 SOCKS5 出口
                  </Typography>
                </Box>
              </Stack>

              <Stack direction="row" spacing={0.5}>
                <Chip
                  size="small"
                  clickable
                  color={
                    chainGuideMode === 'static_exit' ? 'warning' : 'default'
                  }
                  variant={
                    chainGuideMode === 'static_exit' ? 'filled' : 'outlined'
                  }
                  onClick={() => onChainGuideModeChange('static_exit')}
                  label="静态住宅 SOCKS5"
                />
                <Chip
                  size="small"
                  clickable
                  color={
                    chainGuideMode === 'multi_node' ? 'warning' : 'default'
                  }
                  variant={
                    chainGuideMode === 'multi_node' ? 'filled' : 'outlined'
                  }
                  onClick={() => onChainGuideModeChange('multi_node')}
                  label="双节点串联"
                />
              </Stack>
            </Stack>

            {chainGuideMode === 'multi_node' ? (
              <Typography variant="caption" color="text.secondary">
                双节点串联模式：请在左侧节点矩阵依次为两个节点点击「#1 中转」与「#2 落地」胶囊即可完成两跳编排。
              </Typography>
            ) : (
              <>
                {savedExits.length > 0 && (
                  <Stack
                    direction="row"
                    spacing={0.65}
                    sx={{ flexWrap: 'wrap', rowGap: 0.65 }}
                  >
                    {savedExits.map((item) => (
                      <Chip
                        key={item.id}
                        size="small"
                        clickable
                        className="omni-mono"
                        color={
                          activeSavedExitId === item.id ? 'warning' : 'default'
                        }
                        variant={
                          activeSavedExitId === item.id ? 'filled' : 'outlined'
                        }
                        onClick={() => onSelectSavedExit(item)}
                        onDelete={() => onDeleteSavedExit(item.id)}
                        label={`${item.label} (${item.host}:${item.port})`}
                      />
                    ))}
                  </Stack>
                )}

                <Stack direction="row" spacing={1}>
                  <TextField
                    size="small"
                    label="一键粘贴落地串 (ip:端口:账号:密码 或 socks5://)"
                    placeholder="154.12.34.56:10800:user:pass"
                    value={quickExitPaste}
                    onChange={(e) => onQuickExitPasteChange(e.target.value)}
                    sx={{ flex: 1 }}
                  />
                  <Button
                    variant="contained"
                    color="warning"
                    disableElevation
                    onClick={onSmartParseExit}
                    sx={{ flexShrink: 0 }}
                  >
                    识别装填
                  </Button>
                </Stack>

                <Stack
                  direction="row"
                  sx={{
                    justifyContent: 'space-between',
                    alignItems: 'center',
                  }}
                >
                  <Button
                    size="small"
                    variant="text"
                    onClick={onToggleManualExitForm}
                  >
                    {showManualExitForm
                      ? '收起详细字段 ▴'
                      : '手动填写 / 期望出口 IP 校验 ▾'}
                  </Button>
                  {exitHost.trim() && (
                    <Typography
                      variant="caption"
                      className="omni-mono"
                      color="warning.main"
                    >
                      已装填：{exitHost}:{exitPort}
                    </Typography>
                  )}
                </Stack>

                <Collapse in={showManualExitForm}>
                  <Stack spacing={1} sx={{ pt: 0.5 }}>
                    <Stack direction="row" spacing={1}>
                      <TextField
                        size="small"
                        label="备注名称"
                        value={exitLabel}
                        onChange={(e) => onExitLabelChange(e.target.value)}
                        sx={{ flex: 1 }}
                      />
                      <TextField
                        size="small"
                        label="端口"
                        value={exitPort}
                        onChange={(e) => onExitPortChange(e.target.value)}
                        sx={{ width: 92 }}
                      />
                    </Stack>
                    <TextField
                      size="small"
                      label="落地 IP / 域名"
                      value={exitHost}
                      onChange={(e) => onExitHostChange(e.target.value)}
                    />
                    <Stack direction="row" spacing={1}>
                      <TextField
                        size="small"
                        label="用户名"
                        value={exitUsername}
                        onChange={(e) => onExitUsernameChange(e.target.value)}
                        sx={{ flex: 1 }}
                      />
                      <TextField
                        size="small"
                        type="password"
                        label="密码"
                        value={exitPassword}
                        onChange={(e) => onExitPasswordChange(e.target.value)}
                        sx={{ flex: 1 }}
                      />
                    </Stack>
                    <TextField
                      size="small"
                      label="期望出口 IPv4 强校验 (可选)"
                      placeholder="不匹配则拒绝提交连接"
                      value={expectedIpv4}
                      onChange={(e) => onExpectedIpv4Change(e.target.value)}
                    />
                    <Stack direction="row" spacing={1}>
                      <Button
                        size="small"
                        variant="outlined"
                        color="warning"
                        onClick={onSaveCurrentExit}
                      >
                        加密保存此出口
                      </Button>
                      <Button
                        size="small"
                        variant="text"
                        onClick={onClearExitForm}
                      >
                        清空
                      </Button>
                    </Stack>
                  </Stack>
                </Collapse>
              </>
            )}
          </Stack>
        </Paper>
      )}

      {/* 3-Gear Scenario Shield Selector (Replaces 4x Scattered Duplicate Switches) */}
      <Paper
        elevation={0}
        sx={{
          p: 2,
          borderRadius: 2.5,
          border: activeSlot === 'gear' ? '1.5px solid' : '1px solid',
          borderColor:
            activeSlot === 'gear' ? theme.palette.primary.main : 'divider',
        }}
      >
        <Stack spacing={1.25}>
          <Stack
            direction="row"
            sx={{ justifyContent: 'space-between', alignItems: 'center' }}
          >
            <Box>
              <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                3 档场景化接管与防泄漏护盾
              </Typography>
              <Typography variant="caption" color="text.secondary">
                一键匹配网络策略，无需逐项理解底层参数
              </Typography>
            </Box>
            {shieldGear === 'custom' && (
              <Chip
                size="small"
                color="info"
                variant="outlined"
                label="自定义微调"
                sx={{ height: 20, fontSize: 10.5 }}
              />
            )}
          </Stack>

          <Stack spacing={1}>
            {GEAR_CARDS.map(({ key, title, badge, desc, icon: GearIcon }) => {
              const selected = shieldGear === key
              return (
                <Box
                  key={key}
                  onClick={() => onSelectShieldGear(key)}
                  sx={{
                    p: 1.35,
                    borderRadius: 2,
                    cursor: 'pointer',
                    border: '1px solid',
                    borderColor: selected
                      ? alpha(theme.palette.primary.main, 0.75)
                      : 'divider',
                    bgcolor: selected
                      ? alpha(theme.palette.primary.main, isDark ? 0.11 : 0.06)
                      : 'transparent',
                    transition:
                      'border-color 0.15s ease, background-color 0.15s ease',
                    '&:hover': {
                      borderColor: theme.palette.primary.main,
                    },
                  }}
                >
                  <Stack
                    direction="row"
                    spacing={1}
                    sx={{
                      justifyContent: 'space-between',
                      alignItems: 'center',
                      mb: 0.35,
                    }}
                  >
                    <Stack
                      direction="row"
                      spacing={0.75}
                      sx={{ alignItems: 'center' }}
                    >
                      <GearIcon
                        sx={{
                          fontSize: 16,
                          color: selected ? 'primary.main' : 'text.secondary',
                        }}
                      />
                      <Typography variant="body2" sx={{ fontWeight: 700 }}>
                        {title}
                      </Typography>
                    </Stack>
                    <Chip
                      size="small"
                      color={selected ? 'primary' : 'default'}
                      variant={selected ? 'filled' : 'outlined'}
                      className="omni-mono"
                      label={selected ? `当前 · ${badge}` : badge}
                      sx={{ height: 19, fontSize: 10 }}
                    />
                  </Stack>
                  <Typography
                    variant="caption"
                    color="text.secondary"
                    sx={{ display: 'block', lineHeight: 1.4 }}
                  >
                    {desc}
                  </Typography>
                  {key === 'tun' && tunServiceStatus?.supported && (
                    <Stack
                      direction="row"
                      spacing={0.75}
                      sx={{
                        mt: 0.75,
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        flexWrap: 'wrap',
                        rowGap: 0.5,
                      }}
                      onClick={(e) => e.stopPropagation()}
                    >
                      <Chip
                        size="small"
                        color={tunServiceStatus.tunReady ? 'success' : 'warning'}
                        variant="outlined"
                        className="omni-mono"
                        label={
                          tunServiceStatus.isAdmin
                            ? '管理员模式就绪'
                            : tunServiceStatus.running
                              ? '免管理员后台服务就绪'
                              : tunServiceStatus.installed
                                ? '后台服务未运行'
                                : '需安装免管理员后台服务'
                        }
                        sx={{ height: 19, fontSize: 10 }}
                      />
                      {!tunServiceStatus.tunReady && onInstallTunService && (
                        <Button
                          size="small"
                          variant="contained"
                          color="warning"
                          disableElevation
                          disabled={tunServiceBusy}
                          onClick={onInstallTunService}
                          sx={{ py: 0.15, px: 1, fontSize: 11, minHeight: 22 }}
                        >
                          {tunServiceBusy ? '授权安装中...' : '安装免管理员服务'}
                        </Button>
                      )}
                    </Stack>
                  )}
                </Box>
              )
            })}
          </Stack>

          {/* Progressive Disclosure: Fine-Grained Network Overrides */}
          <Accordion
            elevation={0}
            defaultExpanded={shieldGear === 'custom'}
            sx={{
              borderRadius: '10px !important',
              border: '1px solid',
              borderColor: 'divider',
              bgcolor: 'transparent',
              '&::before': { display: 'none' },
            }}
          >
            <AccordionSummary
              expandIcon={<ExpandMoreRoundedIcon fontSize="small" />}
              sx={{ minHeight: 38, px: 1.5 }}
            >
              <Typography variant="caption" sx={{ fontWeight: 700 }}>
                高级底层网络开关微调（按需展开）
              </Typography>
            </AccordionSummary>
            <AccordionDetails sx={{ px: 1.5, pt: 0 }}>
              <Stack spacing={0.75}>
                {[
                  {
                    key: 'insecure_tls',
                    title: '兼容机场自签证书节点 (skip-cert-verify)',
                    desc: '仅对订阅原声明自签的节点放行，常见伪装 SNI 机场必开',
                    checked: allowInsecureTls,
                    onChange: onToggleAllowInsecureTls,
                  },
                  {
                    key: 'sysproxy',
                    title: '自动设置 Windows 系统代理',
                    desc: '接管浏览器与常规桌面应用流量',
                    checked: enableSystemProxy,
                    onChange: onToggleSystemProxy,
                  },
                  {
                    key: 'tun',
                    title: '受控 TUN 虚拟网卡 (L3/L4)',
                    desc: tunServiceStatus?.running
                      ? '免管理员后台服务已就绪，普通权限即可直接启用 Wintun + Fake-IP'
                      : tunServiceStatus?.isAdmin
                        ? '管理员模式已就绪，直接启用 Wintun + Fake-IP + 双核直连防回环'
                        : '安装一次免管理员后台服务后，普通权限即可启用 Wintun + Fake-IP',
                    checked: enableTunMode,
                    onChange: onToggleTunMode,
                  },
                  {
                    key: 'quic',
                    title: '阻断 QUIC 与 853 加密 DNS 侧漏',
                    desc: '强制浏览器回退代理隧道，防止 HTTP/3 直连泄漏',
                    checked: blockQuic,
                    onChange: onToggleBlockQuic,
                  },
                  {
                    key: 'udp',
                    title: '允许客户端 UDP 流量转发',
                    desc: '语音游戏需开启；高风控 AI/电商环境建议关闭',
                    checked: enableUdp,
                    onChange: onToggleUdp,
                  },
                  {
                    key: 'frag',
                    title: '启用 Xray TLS 握手分片抗阻断',
                    desc: '弱网或严格 SNI 审查环境下拆分 ClientHello',
                    checked: enableFragment,
                    onChange: onToggleFragment,
                  },
                ].map((item) => (
                  <Box
                    key={item.key}
                    sx={{
                      py: 0.55,
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: 1,
                    }}
                  >
                    <Box sx={{ minWidth: 0 }}>
                      <Typography variant="caption" sx={{ fontWeight: 600 }}>
                        {item.title}
                      </Typography>
                      <Typography
                        variant="caption"
                        color="text.secondary"
                        sx={{ display: 'block', fontSize: 11 }}
                      >
                        {item.desc}
                      </Typography>
                    </Box>
                    <Switch
                      size="small"
                      checked={item.checked}
                      onChange={(_, checked) => item.onChange(checked)}
                    />
                  </Box>
                ))}
              </Stack>
            </AccordionDetails>
          </Accordion>
        </Stack>
      </Paper>

      {/* Clean Portals to Tier-2 Observation & Tier-3 Core Lab */}
      <Stack direction="row" spacing={1}>
        <Button
          fullWidth
          size="small"
          variant="outlined"
          color="primary"
          startIcon={<RadarRoundedIcon fontSize="small" />}
          onClick={onNavigateShield}
          sx={{ py: 0.85, borderRadius: 2 }}
        >
          体检与解锁中心
        </Button>
        <Button
          fullWidth
          size="small"
          variant="outlined"
          color="secondary"
          startIcon={<ScienceRoundedIcon fontSize="small" />}
          onClick={onNavigateLab}
          sx={{ py: 0.85, borderRadius: 2 }}
        >
          双核工程室
        </Button>
      </Stack>
    </Stack>
  )
}
