import AutoFixHighRoundedIcon from '@mui/icons-material/AutoFixHighRounded'
import BoltRoundedIcon from '@mui/icons-material/BoltRounded'
import HubRoundedIcon from '@mui/icons-material/HubRounded'
import LaptopWindowsRoundedIcon from '@mui/icons-material/LaptopWindowsRounded'
import PlayArrowRoundedIcon from '@mui/icons-material/PlayArrowRounded'
import PowerSettingsNewRoundedIcon from '@mui/icons-material/PowerSettingsNewRounded'
import PublicRoundedIcon from '@mui/icons-material/PublicRounded'
import ReplayRoundedIcon from '@mui/icons-material/ReplayRounded'
import ShieldRoundedIcon from '@mui/icons-material/ShieldRounded'
import {
  Alert,
  Box,
  Button,
  Chip,
  LinearProgress,
  Paper,
  Stack,
  Tooltip,
  Typography,
} from '@mui/material'
import { alpha, useTheme } from '@mui/material/styles'

import type {
  OmniEnvironmentAuditReport,
  OmniNode,
  OmniNodeDelayResult,
  OmniSessionStatus,
} from '@/services/bindings'

import {
  detectNodeRegion,
  formatShieldGearMeta,
  type HopFaultDiagnosis,
  type HopRemedyKind,
  type OpticalSlotKey,
  type ShieldGear,
  type StagedSessionDiff,
} from './helpers'
import type { OpticalViewMode } from './studio-store'

interface RelayTopologyBarProps {
  sessionStatus: OmniSessionStatus
  isConnected: boolean
  isBusySession: boolean
  connectingSession: boolean
  pingingNodes: boolean
  nodesCount: number
  selectedHopNodes: OmniNode[]
  liveHopName?: string
  delayMap: Record<string, OmniNodeDelayResult>
  topology: 'single' | 'chain'
  preset: 'allProxy' | 'chinaDirect'
  viewMode: OpticalViewMode
  activeSlot: OpticalSlotKey
  shieldGear: ShieldGear
  stagedDiff: StagedSessionDiff
  hopFault: HopFaultDiagnosis | null
  exitHost: string
  exitPort: string
  exitLabel: string
  auditReport: OmniEnvironmentAuditReport | null
  onViewModeChange: (next: OpticalViewMode) => void
  onFocusSlot: (slot: OpticalSlotKey) => void
  onTopologyChange: (next: 'single' | 'chain') => void
  onPresetChange: (next: 'allProxy' | 'chinaDirect') => void
  onRemoveHop: (nodeId: string) => void
  onNavigateShield: () => void
  onPickFastestAuto: () => void
  onConnectSession: () => void
  onRevertStaged: () => void
  onDisconnectSession: () => void
  onCancelConnection: () => void
  onTriggerHopRemedy: (kind: HopRemedyKind) => void
}

const OpticalPipeConnector = ({
  active,
  busy,
  color,
}: {
  active: boolean
  busy: boolean
  color: string
}) => (
  <Box
    sx={{
      display: { xs: 'none', lg: 'flex' },
      alignItems: 'center',
      justifyContent: 'center',
      width: 28,
      flexShrink: 0,
    }}
  >
    <svg width="28" height="18" viewBox="0 0 28 18" aria-hidden="true">
      <line
        x1="2"
        y1="9"
        x2="20"
        y2="9"
        stroke={color}
        strokeWidth={active || busy ? 2 : 1.5}
        strokeOpacity={active || busy ? 0.9 : 0.32}
        className={active || busy ? 'omni-flow-line' : undefined}
      />
      <polygon
        points="19,5 26,9 19,13"
        fill={color}
        fillOpacity={active || busy ? 0.95 : 0.35}
      />
    </svg>
  </Box>
)

export const RelayTopologyBar = ({
  sessionStatus,
  isConnected,
  isBusySession,
  connectingSession,
  pingingNodes,
  nodesCount,
  selectedHopNodes,
  liveHopName,
  delayMap,
  topology,
  preset,
  viewMode,
  activeSlot,
  shieldGear,
  stagedDiff,
  hopFault,
  exitHost,
  exitPort,
  exitLabel,
  auditReport,
  onViewModeChange,
  onFocusSlot,
  onTopologyChange,
  onPresetChange,
  onRemoveHop,
  onNavigateShield,
  onPickFastestAuto,
  onConnectSession,
  onRevertStaged,
  onDisconnectSession,
  onCancelConnection,
  onTriggerHopRemedy,
}: RelayTopologyBarProps) => {
  const theme = useTheme()
  const isDark = theme.palette.mode !== 'light'

  const heroAccent = hopFault
    ? theme.palette.error.main
    : isBusySession || stagedDiff.hasStagedChanges
      ? theme.palette.warning.main
      : isConnected
        ? theme.palette.success.main
        : theme.palette.primary.main

  const gearMeta = formatShieldGearMeta(shieldGear)
  const firstHop = selectedHopNodes[0]
  const firstHopRegion = firstHop ? detectNodeRegion(firstHop.name) : null
  const firstHopDelay = firstHop ? delayMap[firstHop.id] : undefined

  const stage2Color =
    firstHop?.engineHint === 'xray'
      ? theme.palette.secondary.main
      : theme.palette.primary.main

  const exitReady =
    Boolean(exitHost.trim()) || selectedHopNodes.length >= 2

  const exitTitle = exitHost.trim()
    ? exitLabel.trim() || `${exitHost.trim()}:${exitPort}`
    : selectedHopNodes.length >= 2
      ? `#2 ${selectedHopNodes[1].name}`
      : '待装填静态住宅 IP'

  const exitSub = exitHost.trim()
    ? `${exitHost.trim()}:${exitPort}`
    : selectedHopNodes.length >= 2
      ? '双机场节点串联出口'
      : '点击在下方选择或粘贴落地'

  const slotBorderStyle = (slot: OpticalSlotKey, accentColor: string) => {
    if (hopFault?.slot === slot) {
      return {
        border: '2px solid',
        borderColor: theme.palette.error.main,
      }
    }
    if (stagedDiff.changedSlots.includes(slot)) {
      return {
        border: '1.5px dashed',
        borderColor: theme.palette.warning.main,
      }
    }
    if (viewMode === 'workbench' && activeSlot === slot) {
      return {
        border: '1.5px solid',
        borderColor: alpha(accentColor, 0.85),
      }
    }
    return {
      border: '1px solid',
      borderColor: 'divider',
    }
  }

  return (
    <Paper
      elevation={0}
      className="omni-dot-grid"
      sx={{
        p: { xs: 1.75, md: 2.25 },
        borderRadius: 3,
        border: '1px solid',
        borderColor: alpha(heroAccent, isConnected || hopFault ? 0.52 : 0.28),
        boxShadow: 'inset 0 1px 0 var(--omni-inner-highlight)',
        backgroundColor: 'background.paper',
        backgroundImage: `linear-gradient(135deg, ${alpha(heroAccent, isDark ? 0.13 : 0.07)} 0%, ${alpha(theme.palette.background.paper, 0.95)} 68%), radial-gradient(rgba(139, 152, 168, 0.14) 1px, transparent 1px)`,
        backgroundSize: 'auto, 18px 18px',
      }}
    >
      <Stack spacing={1.5}>
        {/* Top Deck Header: Status + Topology Intent + View Mode + Commit Trigger */}
        <Stack
          direction={{ xs: 'column', md: 'row' }}
          spacing={1.25}
          sx={{
            justifyContent: 'space-between',
            alignItems: { xs: 'stretch', md: 'center' },
          }}
        >
          <Stack
            direction="row"
            spacing={1.25}
            sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.75 }}
          >
            <Box
              sx={{
                width: 10,
                height: 10,
                borderRadius: '50%',
                bgcolor: heroAccent,
                boxShadow: `0 0 0 4px ${alpha(heroAccent, 0.22)}`,
                flexShrink: 0,
              }}
            />
            <Typography variant="subtitle1" sx={{ fontWeight: 800 }} noWrap>
              {hopFault
                ? `光路受阻 · ${hopFault.shortTitle}`
                : isBusySession
                  ? '正在逐跳验证双核光路...'
                  : stagedDiff.hasStagedChanges
                    ? '草稿待提交'
                    : isConnected
                      ? '隧道在线守护中'
                      : firstHop
                        ? `就绪 · ${firstHopRegion?.flag ?? ''} ${firstHop.name}`
                        : '导入订阅或分享链，一键启动光路'}
            </Typography>

            {isConnected && sessionStatus.observedIpv4 && (
              <Chip
                size="small"
                color="success"
                variant="outlined"
                className="omni-mono"
                label={`EXIT ${sessionStatus.observedIpv4}`}
                sx={{ height: 22 }}
              />
            )}
            {isConnected && sessionStatus.mixedPort && (
              <Chip
                size="small"
                variant="outlined"
                className="omni-mono"
                label={`127.0.0.1:${sessionStatus.mixedPort}`}
                sx={{ height: 22 }}
              />
            )}

            {/* Intent Topology Segmented Switch */}
            <Box
              sx={{
                display: 'inline-flex',
                p: 0.35,
                borderRadius: 1.75,
                border: '1px solid',
                borderColor: 'divider',
                bgcolor: alpha(theme.palette.background.default, 0.72),
              }}
            >
              <Button
                size="small"
                disableElevation
                variant={topology === 'single' ? 'contained' : 'text'}
                color={topology === 'single' ? 'primary' : 'inherit'}
                onClick={() => onTopologyChange('single')}
                sx={{
                  py: 0.3,
                  px: 1.25,
                  minHeight: 24,
                  fontSize: 12,
                  borderRadius: 1.25,
                  fontWeight: topology === 'single' ? 700 : 500,
                }}
              >
                单跳直达
              </Button>
              <Button
                size="small"
                disableElevation
                variant={topology === 'chain' ? 'contained' : 'text'}
                color={topology === 'chain' ? 'warning' : 'inherit'}
                onClick={() => onTopologyChange('chain')}
                sx={{
                  py: 0.3,
                  px: 1.25,
                  minHeight: 24,
                  fontSize: 12,
                  borderRadius: 1.25,
                  fontWeight: topology === 'chain' ? 700 : 500,
                }}
              >
                链式纯净落地
              </Button>
            </Box>
          </Stack>

          {/* Right Controls: Zen/Workbench Toggle + Commit Action */}
          <Stack
            direction="row"
            spacing={1}
            sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.75 }}
          >
            <Box
              sx={{
                display: 'inline-flex',
                p: 0.35,
                borderRadius: 1.75,
                border: '1px solid',
                borderColor: 'divider',
                bgcolor: alpha(theme.palette.background.default, 0.72),
              }}
            >
              <Button
                size="small"
                disableElevation
                variant={viewMode === 'zen' ? 'contained' : 'text'}
                color={viewMode === 'zen' ? 'secondary' : 'inherit'}
                onClick={() => onViewModeChange('zen')}
                sx={{
                  py: 0.3,
                  px: 1.1,
                  minHeight: 24,
                  fontSize: 12,
                  borderRadius: 1.25,
                }}
              >
                随行极简舱
              </Button>
              <Button
                size="small"
                disableElevation
                variant={viewMode === 'workbench' ? 'contained' : 'text'}
                color={viewMode === 'workbench' ? 'secondary' : 'inherit'}
                onClick={() => onViewModeChange('workbench')}
                sx={{
                  py: 0.3,
                  px: 1.1,
                  minHeight: 24,
                  fontSize: 12,
                  borderRadius: 1.25,
                }}
              >
                完整工作台
              </Button>
            </Box>

            {connectingSession ? (
              <Button
                size="small"
                variant="outlined"
                color="warning"
                onClick={onCancelConnection}
              >
                取消连接
              </Button>
            ) : !isConnected ? (
              <>
                <Button
                  size="small"
                  variant="outlined"
                  color="primary"
                  disabled={nodesCount === 0 || pingingNodes || isBusySession}
                  startIcon={<AutoFixHighRoundedIcon fontSize="small" />}
                  onClick={onPickFastestAuto}
                >
                  {pingingNodes ? '测速中...' : '选最快'}
                </Button>
                <Button
                  variant="contained"
                  color="primary"
                  disableElevation
                  disabled={isBusySession}
                  startIcon={<PlayArrowRoundedIcon />}
                  onClick={onConnectSession}
                  sx={{ px: 2.25, fontWeight: 700 }}
                >
                  {sessionStatus.phase === 'disconnected'
                    ? '启动光路'
                    : '重新连接'}
                </Button>
                {sessionStatus.phase !== 'disconnected' && (
                  <Button
                    size="small"
                    variant="outlined"
                    color="error"
                    disabled={isBusySession}
                    onClick={onDisconnectSession}
                  >
                    重置
                  </Button>
                )}
              </>
            ) : stagedDiff.hasStagedChanges ? (
              <>
                <Button
                  variant="contained"
                  color="warning"
                  disableElevation
                  disabled={isBusySession}
                  startIcon={<BoltRoundedIcon />}
                  onClick={onConnectSession}
                  sx={{ px: 2, fontWeight: 700 }}
                >
                  {stagedDiff.summaryLabel || '应用变更'}
                </Button>
                <Tooltip title="撤销未提交修改，恢复为当前在线配置">
                  <Button
                    size="small"
                    variant="outlined"
                    color="inherit"
                    onClick={onRevertStaged}
                    sx={{ minWidth: 34, px: 1 }}
                  >
                    <ReplayRoundedIcon fontSize="small" />
                  </Button>
                </Tooltip>
                <Button
                  size="small"
                  variant="outlined"
                  color="error"
                  disabled={isBusySession}
                  onClick={onDisconnectSession}
                >
                  断开
                </Button>
              </>
            ) : (
              <Button
                variant="outlined"
                color="error"
                disabled={isBusySession}
                startIcon={<PowerSettingsNewRoundedIcon />}
                onClick={onDisconnectSession}
                sx={{ fontWeight: 700 }}
              >
                断开隧道
              </Button>
            )}
          </Stack>
        </Stack>

        {/* Magnetic Optical Slot Track */}
        <Box
          sx={{
            display: 'flex',
            flexDirection: { xs: 'column', lg: 'row' },
            alignItems: 'stretch',
            gap: { xs: 1, lg: 0 },
          }}
        >
          {/* Slot 01: Shield Gear & Local Ingress */}
          <Box
            onClick={() => onFocusSlot('gear')}
            sx={{
              flex: '1 1 0',
              minWidth: 0,
              p: 1.35,
              borderRadius: 2,
              cursor: 'pointer',
              ...slotBorderStyle('gear', theme.palette.primary.main),
              bgcolor: alpha(
                theme.palette.background.default,
                isDark ? 0.68 : 0.74,
              ),
              transition: 'border-color 0.15s ease',
            }}
          >
            <Stack spacing={0.35}>
              <Stack
                direction="row"
                sx={{ justifyContent: 'space-between', alignItems: 'center' }}
              >
                <Stack direction="row" spacing={0.6} sx={{ alignItems: 'center' }}>
                  <LaptopWindowsRoundedIcon
                    sx={{ fontSize: 15, color: 'primary.main' }}
                  />
                  <Typography
                    variant="caption"
                    color="text.secondary"
                    sx={{ fontSize: 11 }}
                  >
                    01 · 接入与护盾档位
                  </Typography>
                </Stack>
                {stagedDiff.changedSlots.includes('gear') && (
                  <Chip
                    size="small"
                    color="warning"
                    label="待切换"
                    sx={{ height: 17, fontSize: 10 }}
                  />
                )}
              </Stack>
              <Typography variant="body2" sx={{ fontWeight: 700 }} noWrap>
                {gearMeta.title}
              </Typography>
              <Typography
                variant="caption"
                color="text.secondary"
                noWrap
                sx={{ fontSize: 11 }}
              >
                {gearMeta.subtitle}
              </Typography>
            </Stack>
          </Box>

          <OpticalPipeConnector
            active={isConnected}
            busy={isBusySession}
            color={stage2Color}
          />

          {/* Slot 02: #1 Transit / Single Hop */}
          <Box
            onClick={() => onFocusSlot('hop1')}
            sx={{
              flex: '1.3 1 0',
              minWidth: 0,
              p: 1.35,
              borderRadius: 2,
              cursor: 'pointer',
              ...slotBorderStyle('hop1', stage2Color),
              bgcolor: alpha(
                theme.palette.background.default,
                isDark ? 0.68 : 0.74,
              ),
              transition: 'border-color 0.15s ease',
            }}
          >
            <Stack spacing={0.4}>
              <Stack
                direction="row"
                sx={{ justifyContent: 'space-between', alignItems: 'center' }}
              >
                <Stack direction="row" spacing={0.6} sx={{ alignItems: 'center' }}>
                  <HubRoundedIcon sx={{ fontSize: 15, color: stage2Color }} />
                  <Typography
                    variant="caption"
                    color="text.secondary"
                    sx={{ fontSize: 11 }}
                  >
                    {topology === 'chain'
                      ? '02 · #1 过墙中转槽'
                      : '02 · 高速单跳槽'}
                  </Typography>
                </Stack>
                {firstHopDelay?.healthy && firstHopDelay.delayMs > 0 ? (
                  <Typography
                    variant="caption"
                    className="omni-mono"
                    sx={{
                      fontWeight: 700,
                      color: 'success.main',
                      fontSize: 11,
                    }}
                  >
                    {firstHopDelay.delayMs}ms
                  </Typography>
                ) : stagedDiff.changedSlots.includes('hop1') ? (
                  <Chip
                    size="small"
                    color="warning"
                    label="待切换"
                    sx={{ height: 17, fontSize: 10 }}
                  />
                ) : null}
              </Stack>

              {!firstHop ? (
                <Typography variant="body2" color="text.secondary" noWrap>
                  点击在下方节点矩阵选择节点
                </Typography>
              ) : (
                <Stack
                  direction="row"
                  spacing={0.6}
                  sx={{ alignItems: 'center', justifyContent: 'space-between' }}
                >
                  <Typography variant="body2" sx={{ fontWeight: 700 }} noWrap>
                    {firstHopRegion?.flag} {firstHop.name}
                  </Typography>
                  <Chip
                    size="small"
                    variant="outlined"
                    className="omni-mono"
                    color={firstHop.engineHint === 'xray' ? 'secondary' : 'primary'}
                    label={firstHop.protocol.toUpperCase()}
                    onDelete={(e) => {
                      e.stopPropagation()
                      onRemoveHop(firstHop.id)
                    }}
                    sx={{ height: 20, fontSize: 10.5, flexShrink: 0 }}
                  />
                </Stack>
              )}

              <Typography
                variant="caption"
                color="text.secondary"
                noWrap
                sx={{ fontSize: 11 }}
              >
                {stagedDiff.changedSlots.includes('hop1') && liveHopName
                  ? `当前在线: ${liveHopName}`
                  : firstHop?.declaredInsecureTls
                    ? '该节点声明自签伪装证书 (自签TLS)'
                    : '单击装填草稿 · 双击节点卡片立即热切'}
              </Typography>
            </Stack>
          </Box>

          {/* Slot 03 (Chain Mode ONLY): #2 Clean Residential Exit */}
          {topology === 'chain' && (
            <>
              <OpticalPipeConnector
                active={isConnected && exitReady}
                busy={isBusySession}
                color={theme.palette.warning.main}
              />
              <Box
                onClick={() => onFocusSlot('hop2')}
                sx={{
                  flex: '1.2 1 0',
                  minWidth: 0,
                  p: 1.35,
                  borderRadius: 2,
                  cursor: 'pointer',
                  ...slotBorderStyle('hop2', theme.palette.warning.main),
                  bgcolor: alpha(
                    theme.palette.background.default,
                    isDark ? 0.68 : 0.74,
                  ),
                  transition: 'border-color 0.15s ease',
                }}
              >
                <Stack spacing={0.35}>
                  <Stack
                    direction="row"
                    sx={{ justifyContent: 'space-between', alignItems: 'center' }}
                  >
                    <Stack
                      direction="row"
                      spacing={0.6}
                      sx={{ alignItems: 'center' }}
                    >
                      <PublicRoundedIcon
                        sx={{ fontSize: 15, color: 'warning.main' }}
                      />
                      <Typography
                        variant="caption"
                        color="text.secondary"
                        sx={{ fontSize: 11 }}
                      >
                        03 · #2 纯净落地槽
                      </Typography>
                    </Stack>
                    <Chip
                      size="small"
                      color={exitReady ? 'warning' : 'default'}
                      variant="outlined"
                      className="omni-mono"
                      label={
                        stagedDiff.changedSlots.includes('hop2')
                          ? '待切换'
                          : exitReady
                            ? 'DPAPI'
                            : '未配置'
                      }
                      sx={{ height: 18, fontSize: 10 }}
                    />
                  </Stack>

                  <Typography
                    variant="body2"
                    sx={{
                      fontWeight: 700,
                      color: exitReady ? 'warning.main' : 'text.secondary',
                    }}
                    noWrap
                  >
                    {exitTitle}
                  </Typography>

                  <Typography
                    variant="caption"
                    color="text.secondary"
                    className="omni-mono"
                    noWrap
                    sx={{ fontSize: 11 }}
                  >
                    {exitSub}
                  </Typography>
                </Stack>
              </Box>
            </>
          )}

          <OpticalPipeConnector
            active={isConnected}
            busy={isBusySession}
            color={theme.palette.success.main}
          />

          {/* Final Slot: Routing Preset & Anti-Leak Shield Radar */}
          <Box
            onClick={onNavigateShield}
            sx={{
              flex: '0.95 1 0',
              minWidth: 0,
              p: 1.35,
              borderRadius: 2,
              cursor: 'pointer',
              border: '1px solid',
              borderColor: 'divider',
              bgcolor: alpha(
                theme.palette.background.default,
                isDark ? 0.68 : 0.74,
              ),
              transition: 'border-color 0.15s ease',
              '&:hover': {
                borderColor: theme.palette.success.main,
              },
            }}
          >
            <Stack spacing={0.4}>
              <Stack
                direction="row"
                sx={{ justifyContent: 'space-between', alignItems: 'center' }}
              >
                <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center' }}>
                  <ShieldRoundedIcon
                    sx={{ fontSize: 15, color: 'success.main' }}
                  />
                  <Typography
                    variant="caption"
                    color="text.secondary"
                    sx={{ fontSize: 11 }}
                  >
                    {topology === 'chain' ? '04 · 分流与体检' : '03 · 分流与体检'}
                  </Typography>
                </Stack>
                <Chip
                  size="small"
                  clickable
                  color="secondary"
                  variant="outlined"
                  label={preset === 'chinaDirect' ? '国内直连' : '全局代理'}
                  onClick={(e) => {
                    e.stopPropagation()
                    onPresetChange(
                      preset === 'chinaDirect' ? 'allProxy' : 'chinaDirect',
                    )
                  }}
                  sx={{ height: 19, fontSize: 10.5 }}
                />
              </Stack>
              <Typography variant="body2" sx={{ fontWeight: 700 }} noWrap>
                {auditReport
                  ? `防泄漏护盾 ${auditReport.score}/100`
                  : '6 维防泄漏与 AI 预检'}
              </Typography>
              <Typography
                variant="caption"
                color="text.secondary"
                noWrap
                sx={{ fontSize: 11 }}
              >
                点击前往观测与体检中心 ➔
              </Typography>
            </Stack>
          </Box>
        </Box>

        {/* Per-Hop Live Pulse Indicator During Connection */}
        {isBusySession && (
          <Stack spacing={0.75}>
            <LinearProgress color="warning" sx={{ borderRadius: 1 }} />
            <Stack
              direction="row"
              spacing={1}
              sx={{
                justifyContent: 'space-between',
                flexWrap: 'wrap',
                fontSize: 11.5,
                color: 'text.secondary',
              }}
            >
              <span>① 编译双核配置 ✓</span>
              <span>② 验证 #1 前置握手...</span>
              <span>
                ③ {topology === 'chain' ? '核验 #2 纯净落地出口' : '测定真实出口 IPv4'}
              </span>
              <span>④ 挂载防泄漏护盾</span>
            </Stack>
          </Stack>
        )}

        {/* Inline Hop-Level Fault Diagnosis & 1-Click Remedy */}
        {!isBusySession && hopFault && (
          <Alert
            severity="error"
            sx={{ py: 0.5 }}
            action={
              hopFault.remedyKind && hopFault.remedyLabel ? (
                <Button
                  size="small"
                  color="error"
                  variant="contained"
                  disableElevation
                  onClick={() => {
                    if (hopFault.remedyKind) {
                      onTriggerHopRemedy(hopFault.remedyKind)
                    }
                  }}
                  sx={{ whiteSpace: 'nowrap' }}
                >
                  {hopFault.remedyLabel}
                </Button>
              ) : undefined
            }
          >
            <Typography variant="body2" sx={{ fontWeight: 700 }}>
              {hopFault.shortTitle}
            </Typography>
            <Typography variant="caption" sx={{ display: 'block' }}>
              {hopFault.detail}
            </Typography>
          </Alert>
        )}

        {/* Staged Changes Guidance Strip */}
        {!isBusySession && !hopFault && stagedDiff.hasStagedChanges && (
          <Alert
            severity="warning"
            sx={{ py: 0.35 }}
            action={
              <Button
                size="small"
                color="warning"
                variant="contained"
                disableElevation
                onClick={onConnectSession}
                sx={{ whiteSpace: 'nowrap' }}
              >
                立即应用
              </Button>
            }
          >
            <Typography variant="caption">
              {liveHopName
                ? `当前仍在线运行「${liveHopName}」；新选配置已装填草稿，点击「${stagedDiff.summaryLabel}」即可无感切换。`
                : '配置已变更并处于待应用草稿状态，点击右侧按钮立即应用到当前会话。'}
            </Typography>
          </Alert>
        )}
      </Stack>
    </Paper>
  )
}
