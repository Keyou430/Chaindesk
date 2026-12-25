import AddLinkRoundedIcon from '@mui/icons-material/AddLinkRounded'
import AutoFixHighRoundedIcon from '@mui/icons-material/AutoFixHighRounded'
import CampaignRoundedIcon from '@mui/icons-material/CampaignRounded'
import CheckCircleRoundedIcon from '@mui/icons-material/CheckCircleRounded'
import ContentPasteGoRoundedIcon from '@mui/icons-material/ContentPasteGoRounded'
import ExpandLessRoundedIcon from '@mui/icons-material/ExpandLessRounded'
import ExpandMoreRoundedIcon from '@mui/icons-material/ExpandMoreRounded'
import QrCode2RoundedIcon from '@mui/icons-material/QrCode2Rounded'
import RadarRoundedIcon from '@mui/icons-material/RadarRounded'
import SpeedRoundedIcon from '@mui/icons-material/SpeedRounded'
import SyncRoundedIcon from '@mui/icons-material/SyncRounded'
import {
  Alert,
  Box,
  Button,
  Checkbox,
  Chip,
  Collapse,
  FormControlLabel,
  IconButton,
  LinearProgress,
  Paper,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import { alpha, useTheme } from '@mui/material/styles'
import { useMemo, useState } from 'react'

import type { OmniNode, OmniNodeDelayResult } from '@/services/bindings'

import {
  detectNodeRegion,
  formatPingErrorLabel,
  formatSignalBars,
  groupAvailableRegions,
  latencyBadgeColor,
  type NodeRegionCode,
  type OpticalSlotKey,
  type QuickNodeScope,
} from './helpers'

interface NodeMatrixPanelProps {
  profileName: string
  remoteUrl: string
  rawInput: string
  detectedFormat: string | null
  showRawPaste: boolean
  quotaInfo: { usedGb: string; totalGb: string; percent: number } | null
  updateIntervalHours?: number | null
  nodes: OmniNode[]
  cleanNodes: OmniNode[]
  incompatibleNodes: OmniNode[]
  infoAnnouncements: string[]
  displayedNodes: OmniNode[]
  selectedHops: string[]
  topology: 'single' | 'chain'
  activeSlot: OpticalSlotKey
  regionFilter: NodeRegionCode
  nodeFilter: string
  nodeScope: QuickNodeScope
  sortByDelay: boolean
  pingingNodes: boolean
  allowInsecureTls: boolean
  delayMap: Record<string, OmniNodeDelayResult>
  onRemoteUrlChange: (value: string) => void
  onRawInputChange: (value: string) => void
  onToggleRawPaste: () => void
  onSmartInputImport: () => void
  onClipboardImport: () => void
  onRawImport: () => void
  onClearRaw: () => void
  onQrFileSelected: (file?: File | null) => void
  onSyncFromProfiles: () => void
  onRegionFilterChange: (region: NodeRegionCode) => void
  onNodeFilterChange: (value: string) => void
  onNodeScopeChange: (scope: QuickNodeScope) => void
  onSortByDelayChange: (checked: boolean) => void
  onBatchPing: () => void
  onPickFastestAuto: () => void
  onEnableInsecureTlsAndReping: () => void
  onSelectNode: (nodeId: string) => void
  onDoubleClickNode: (nodeId: string) => void
  onAssignChainRole: (nodeId: string, role: 'relay' | 'exit') => void
  onShareQr: (node: OmniNode) => void
}

const SignalStrengthBars = ({
  bars,
  color,
}: {
  bars: 0 | 1 | 2 | 3
  color: string
}) => (
  <svg width="15" height="12" viewBox="0 0 15 12" aria-hidden="true">
    <rect
      x="1"
      y="7"
      width="3"
      height="5"
      rx="1"
      fill={color}
      fillOpacity={bars >= 1 ? 0.95 : 0.2}
    />
    <rect
      x="6"
      y="4"
      width="3"
      height="8"
      rx="1"
      fill={color}
      fillOpacity={bars >= 2 ? 0.95 : 0.2}
    />
    <rect
      x="11"
      y="1"
      width="3"
      height="11"
      rx="1"
      fill={color}
      fillOpacity={bars >= 3 ? 0.95 : 0.2}
    />
  </svg>
)

export const NodeMatrixPanel = ({
  profileName,
  remoteUrl,
  rawInput,
  detectedFormat,
  showRawPaste,
  quotaInfo,
  updateIntervalHours,
  nodes,
  cleanNodes,
  incompatibleNodes,
  infoAnnouncements,
  displayedNodes,
  selectedHops,
  topology,
  activeSlot,
  regionFilter,
  nodeFilter,
  nodeScope,
  sortByDelay,
  pingingNodes,
  allowInsecureTls,
  delayMap,
  onRemoteUrlChange,
  onRawInputChange,
  onToggleRawPaste,
  onSmartInputImport,
  onClipboardImport,
  onRawImport,
  onClearRaw,
  onQrFileSelected,
  onSyncFromProfiles,
  onRegionFilterChange,
  onNodeFilterChange,
  onNodeScopeChange,
  onSortByDelayChange,
  onBatchPing,
  onPickFastestAuto,
  onEnableInsecureTlsAndReping,
  onSelectNode,
  onDoubleClickNode,
  onAssignChainRole,
  onShareQr,
}: NodeMatrixPanelProps) => {
  const theme = useTheme()
  const isDark = theme.palette.mode !== 'light'
  const [showImportDrawer, setShowImportDrawer] = useState(false)
  const [showIncompatible, setShowIncompatible] = useState(false)

  const regionPills = useMemo(
    () => groupAvailableRegions(cleanNodes),
    [cleanNodes],
  )

  const tlsFailedCount = Object.values(delayMap).filter(
    (d) => !d.healthy && d.errorCode === 'PING_TLS_FAILED',
  ).length
  const selfSignedCount = cleanNodes.filter((n) => n.declaredInsecureTls).length
  const isImportExpanded = nodes.length === 0 || showImportDrawer

  return (
    <Stack spacing={1.75}>
      {/* Collapsible Subscription Source Capsule vs. Expanded Import Card */}
      {!isImportExpanded ? (
        <Paper
          elevation={0}
          sx={{
            px: 2,
            py: 1.35,
            borderRadius: 2.5,
            border: '1px solid',
            borderColor: 'divider',
            bgcolor: alpha(
              theme.palette.background.paper,
              isDark ? 0.85 : 0.96,
            ),
          }}
        >
          <Stack spacing={1}>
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
              <Stack
                direction="row"
                spacing={0.85}
                sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.5 }}
              >
                <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                  {profileName.trim() || '当前订阅源'}
                </Typography>
                {detectedFormat && (
                  <Chip
                    size="small"
                    color="info"
                    variant="outlined"
                    className="omni-mono"
                    label={detectedFormat}
                    sx={{ height: 20, fontSize: 10.5 }}
                  />
                )}
                <Chip
                  size="small"
                  color="primary"
                  variant="outlined"
                  label={`${cleanNodes.length} 可用节点`}
                  sx={{ height: 20, fontSize: 10.5 }}
                />
                {allowInsecureTls && selfSignedCount > 0 && (
                  <Chip
                    size="small"
                    color="warning"
                    variant="outlined"
                    label={`自签兼容 (${selfSignedCount})`}
                    sx={{ height: 20, fontSize: 10.5 }}
                  />
                )}
                {quotaInfo && (
                  <Stack
                    direction="row"
                    spacing={0.75}
                    sx={{
                      alignItems: 'center',
                      px: 1,
                      py: 0.25,
                      borderRadius: 1.5,
                      bgcolor: alpha(theme.palette.info.main, 0.08),
                    }}
                  >
                    <Typography
                      variant="caption"
                      className="omni-mono"
                      sx={{ fontSize: 11, fontWeight: 600 }}
                    >
                      {quotaInfo.usedGb}/{quotaInfo.totalGb} GB (
                      {quotaInfo.percent}%)
                    </Typography>
                    <Box sx={{ width: 52 }}>
                      <LinearProgress
                        variant="determinate"
                        value={quotaInfo.percent}
                        color={quotaInfo.percent > 85 ? 'warning' : 'info'}
                        sx={{ height: 4, borderRadius: 2 }}
                      />
                    </Box>
                  </Stack>
                )}
              </Stack>

              <Stack
                direction="row"
                spacing={0.5}
                sx={{ alignItems: 'center', flexWrap: 'wrap' }}
              >
                <Button
                  size="small"
                  variant="text"
                  startIcon={<SyncRoundedIcon fontSize="small" />}
                  onClick={onSyncFromProfiles}
                  sx={{ px: 0.85, fontSize: 12 }}
                >
                  刷新订阅
                </Button>
                <Button
                  size="small"
                  variant="text"
                  color="secondary"
                  startIcon={<ContentPasteGoRoundedIcon fontSize="small" />}
                  onClick={onClipboardImport}
                  sx={{ px: 0.85, fontSize: 12 }}
                >
                  剪贴板导入
                </Button>
                <Button
                  size="small"
                  variant="outlined"
                  startIcon={<AddLinkRoundedIcon fontSize="small" />}
                  endIcon={<ExpandMoreRoundedIcon fontSize="small" />}
                  onClick={() => setShowImportDrawer(true)}
                  sx={{ px: 1.1, fontSize: 12 }}
                >
                  换源 / 导入
                </Button>
              </Stack>
            </Stack>

            {infoAnnouncements.length > 0 && (
              <Stack
                direction="row"
                spacing={0.75}
                sx={{
                  alignItems: 'center',
                  px: 1.1,
                  py: 0.5,
                  borderRadius: 1.5,
                  bgcolor: alpha(
                    theme.palette.text.primary,
                    isDark ? 0.04 : 0.03,
                  ),
                }}
              >
                <CampaignRoundedIcon
                  sx={{ fontSize: 15, color: 'text.secondary', flexShrink: 0 }}
                />
                <Typography
                  variant="caption"
                  color="text.secondary"
                  noWrap
                  sx={{ fontSize: 11.5 }}
                >
                  {infoAnnouncements.join('  ·  ')}
                </Typography>
              </Stack>
            )}
          </Stack>
        </Paper>
      ) : (
        <Paper
          elevation={0}
          sx={{
            p: 2,
            borderRadius: 2.5,
            border: '1px solid',
            borderColor: 'divider',
          }}
        >
          <Stack spacing={1.25}>
            <Stack
              direction="row"
              sx={{
                justifyContent: 'space-between',
                alignItems: 'center',
                flexWrap: 'wrap',
                gap: 1,
              }}
            >
              <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                  智能导入与订阅解析
                </Typography>
                {detectedFormat && (
                  <Chip
                    size="small"
                    color="info"
                    variant="outlined"
                    className="omni-mono"
                    label={detectedFormat}
                    sx={{ height: 20, fontSize: 10.5 }}
                  />
                )}
              </Stack>

              <Stack
                direction="row"
                spacing={0.5}
                sx={{ alignItems: 'center' }}
              >
                <Tooltip title="识别二维码图片">
                  <Button
                    size="small"
                    variant="text"
                    component="label"
                    startIcon={<QrCode2RoundedIcon fontSize="small" />}
                    sx={{ px: 0.75, fontSize: 12 }}
                  >
                    二维码
                    <input
                      hidden
                      type="file"
                      accept="image/png,image/jpeg,image/gif"
                      onChange={(e) => onQrFileSelected(e.target.files?.[0])}
                    />
                  </Button>
                </Tooltip>
                <Button
                  size="small"
                  variant="text"
                  startIcon={<SyncRoundedIcon fontSize="small" />}
                  onClick={onSyncFromProfiles}
                  sx={{ px: 0.75, fontSize: 12 }}
                >
                  同步订阅页
                </Button>
                <Button
                  size="small"
                  variant="text"
                  onClick={onToggleRawPaste}
                  sx={{ px: 0.75, fontSize: 12 }}
                >
                  {showRawPaste ? '收起文本 ▴' : 'YAML / Base64'}
                </Button>
                {nodes.length > 0 && (
                  <Button
                    size="small"
                    variant="outlined"
                    endIcon={<ExpandLessRoundedIcon fontSize="small" />}
                    onClick={() => setShowImportDrawer(false)}
                    sx={{ px: 1, fontSize: 12 }}
                  >
                    折叠
                  </Button>
                )}
              </Stack>
            </Stack>

            <Stack
              direction={{ xs: 'column', sm: 'row' }}
              spacing={1}
              sx={{ alignItems: { xs: 'stretch', sm: 'center' } }}
            >
              <TextField
                size="small"
                placeholder="粘贴机场订阅链接（https://...）或 vless / vmess / ss / hy2 节点分享链"
                value={remoteUrl}
                onChange={(e) => onRemoteUrlChange(e.target.value)}
                sx={{ flex: 1 }}
              />
              <Button
                variant="contained"
                disableElevation
                onClick={() => {
                  onSmartInputImport()
                  setShowImportDrawer(false)
                }}
                sx={{ flexShrink: 0 }}
              >
                一键导入
              </Button>
              <Button
                variant="outlined"
                color="secondary"
                startIcon={<ContentPasteGoRoundedIcon />}
                onClick={() => {
                  onClipboardImport()
                  setShowImportDrawer(false)
                }}
                sx={{ flexShrink: 0 }}
              >
                剪贴板
              </Button>
            </Stack>

            {quotaInfo && (
              <Box
                sx={{
                  p: 1.15,
                  borderRadius: 2,
                  bgcolor: alpha(theme.palette.info.main, 0.08),
                  border: '1px solid',
                  borderColor: alpha(theme.palette.info.main, 0.25),
                }}
              >
                <Stack
                  direction="row"
                  sx={{ justifyContent: 'space-between', mb: 0.5 }}
                >
                  <Typography
                    variant="caption"
                    className="omni-mono"
                    sx={{ fontWeight: 600 }}
                  >
                    已用 {quotaInfo.usedGb} GB / {quotaInfo.totalGb} GB (
                    {quotaInfo.percent}%)
                  </Typography>
                  {updateIntervalHours ? (
                    <Typography variant="caption" color="text.secondary">
                      每 {updateIntervalHours}h 自动更新
                    </Typography>
                  ) : null}
                </Stack>
                <LinearProgress
                  variant="determinate"
                  value={quotaInfo.percent}
                  color={quotaInfo.percent > 85 ? 'warning' : 'info'}
                  sx={{ height: 5, borderRadius: 3 }}
                />
              </Box>
            )}

            <Collapse in={showRawPaste}>
              <Stack spacing={1.25} sx={{ pt: 0.5 }}>
                <TextField
                  multiline
                  minRows={3}
                  maxRows={6}
                  fullWidth
                  placeholder="粘贴 Clash YAML、Base64 订阅文本、多行 URI 或 Xray JSON..."
                  value={rawInput}
                  onChange={(e) => onRawInputChange(e.target.value)}
                />
                <Stack direction="row" spacing={1}>
                  <Button
                    variant="contained"
                    disableElevation
                    onClick={() => {
                      onRawImport()
                      setShowImportDrawer(false)
                    }}
                  >
                    解析并导入
                  </Button>
                  <Button variant="text" onClick={onClearRaw}>
                    清空
                  </Button>
                </Stack>
              </Stack>
            </Collapse>
          </Stack>
        </Paper>
      )}

      {/* Purified Region-Grouped Node Matrix */}
      <Paper
        elevation={0}
        sx={{
          p: 2,
          borderRadius: 2.5,
          border: activeSlot === 'hop1' ? '1.5px solid' : '1px solid',
          borderColor:
            activeSlot === 'hop1'
              ? alpha(theme.palette.primary.main, 0.6)
              : 'divider',
        }}
      >
        {cleanNodes.length === 0 && incompatibleNodes.length === 0 ? (
          <Stack
            spacing={1.5}
            sx={{ py: 5, alignItems: 'center', textAlign: 'center' }}
          >
            <RadarRoundedIcon sx={{ fontSize: 42, color: 'text.disabled' }} />
            <Typography variant="subtitle1" sx={{ fontWeight: 700 }}>
              等待装填过墙节点
            </Typography>
            <Typography variant="body2" color="text.secondary">
              复制机场订阅链接或分享链后，点击下方按钮即可解析、自动归类地区并测速。
            </Typography>
            <Stack direction="row" spacing={1}>
              <Button
                variant="contained"
                disableElevation
                startIcon={<ContentPasteGoRoundedIcon />}
                onClick={onClipboardImport}
              >
                从剪贴板一键导入
              </Button>
              <Button
                variant="outlined"
                startIcon={<SyncRoundedIcon />}
                onClick={onSyncFromProfiles}
              >
                读取已保存订阅
              </Button>
            </Stack>
          </Stack>
        ) : (
          <Stack spacing={1.4}>
            {/* Row 1: Search & Ping Actions */}
            <Stack
              direction={{ xs: 'column', sm: 'row' }}
              spacing={1}
              sx={{
                justifyContent: 'space-between',
                alignItems: { xs: 'stretch', sm: 'center' },
              }}
            >
              <TextField
                size="small"
                placeholder="搜索地区、节点名称或协议..."
                value={nodeFilter}
                onChange={(e) => onNodeFilterChange(e.target.value)}
                sx={{ flex: 1, minWidth: 180 }}
              />
              <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                <Button
                  size="small"
                  variant="outlined"
                  disabled={pingingNodes || cleanNodes.length === 0}
                  startIcon={<SpeedRoundedIcon />}
                  onClick={onBatchPing}
                >
                  {pingingNodes ? '并发测速中...' : '一键测速'}
                </Button>
                <Button
                  size="small"
                  variant="contained"
                  color="primary"
                  disableElevation
                  disabled={pingingNodes || cleanNodes.length === 0}
                  startIcon={<AutoFixHighRoundedIcon />}
                  onClick={onPickFastestAuto}
                >
                  智能选最快
                </Button>
              </Stack>
            </Stack>

            {/* Row 2: Region Filter Pills */}
            {regionPills.length > 1 && (
              <Stack
                direction="row"
                spacing={0.65}
                sx={{ flexWrap: 'wrap', rowGap: 0.65 }}
              >
                {regionPills.map((pill) => {
                  const active = regionFilter === pill.code
                  return (
                    <Chip
                      key={pill.code}
                      size="small"
                      clickable
                      color={active ? 'primary' : 'default'}
                      variant={active ? 'filled' : 'outlined'}
                      onClick={() => onRegionFilterChange(pill.code)}
                      label={`${pill.flag} ${pill.label} (${pill.count})`}
                      sx={{
                        height: 25,
                        fontSize: 11.5,
                        fontWeight: active ? 700 : 500,
                      }}
                    />
                  )
                })}
              </Stack>
            )}

            {/* Row 3: Quick Scope + Double-Click Hint + Sort Toggle */}
            <Stack
              direction="row"
              spacing={1}
              sx={{
                justifyContent: 'space-between',
                alignItems: 'center',
                flexWrap: 'wrap',
                rowGap: 0.5,
              }}
            >
              <Stack
                direction="row"
                spacing={0.65}
                sx={{ flexWrap: 'wrap', rowGap: 0.65, alignItems: 'center' }}
              >
                {(
                  [
                    ['all', '全部范围'],
                    ['fast', '⚡ <180ms'],
                    ['xray', 'VLESS / Xray'],
                    ['selected', `已装填 (${selectedHops.length})`],
                  ] as const
                ).map(([scopeKey, label]) => (
                  <Chip
                    key={scopeKey}
                    size="small"
                    clickable
                    color={nodeScope === scopeKey ? 'secondary' : 'default'}
                    variant={nodeScope === scopeKey ? 'filled' : 'outlined'}
                    onClick={() => onNodeScopeChange(scopeKey)}
                    label={label}
                    sx={{ height: 22, fontSize: 11 }}
                  />
                ))}
                <Typography
                  variant="caption"
                  color="text.secondary"
                  sx={{
                    display: { xs: 'none', md: 'inline' },
                    pl: 0.5,
                    fontSize: 11,
                  }}
                >
                  单击装填光路 · 双击即刻接通
                </Typography>
              </Stack>
              <FormControlLabel
                sx={{ mr: 0 }}
                control={
                  <Checkbox
                    size="small"
                    checked={sortByDelay}
                    onChange={(e) => onSortByDelayChange(e.target.checked)}
                  />
                }
                label={<Typography variant="caption">低延迟优先</Typography>}
              />
            </Stack>

            {/* Proactive Self-Signed Certificate Compatibility Banner */}
            {!allowInsecureTls && (tlsFailedCount > 0 || selfSignedCount > 0) && (
              <Alert
                severity="warning"
                action={
                  <Button
                    size="small"
                    color="warning"
                    variant="contained"
                    disableElevation
                    disabled={pingingNodes}
                    onClick={onEnableInsecureTlsAndReping}
                    sx={{ whiteSpace: 'nowrap' }}
                  >
                    开启兼容并测速
                  </Button>
                }
              >
                {tlsFailedCount > 0
                  ? `检测到 ${tlsFailedCount} 个节点因机场自签证书握手被拒（PING_TLS_FAILED），开启兼容后即可恢复正常测速与连接。`
                  : `当前订阅包含 ${selfSignedCount} 个声明自签伪装证书（skip-cert-verify）的节点，建议开启兼容以免测速超时。`}
              </Alert>
            )}

            {/* Purified High-Signal 2-Column Matrix Grid */}
            {displayedNodes.length === 0 ? (
              <Box
                sx={{
                  py: 4,
                  textAlign: 'center',
                  borderRadius: 2,
                  border: '1px dashed',
                  borderColor: 'divider',
                }}
              >
                <Typography variant="body2" color="text.secondary">
                  当前筛选条件下无匹配节点，可切换上方地区或范围标签。
                </Typography>
              </Box>
            ) : (
              <Box
                sx={{
                  display: 'grid',
                  gridTemplateColumns: {
                    xs: '1fr',
                    md: 'repeat(2, minmax(0, 1fr))',
                  },
                  gap: 1.1,
                  maxHeight: 540,
                  overflowY: 'auto',
                  pr: 0.5,
                }}
              >
                {displayedNodes.map((node) => {
                  const hopIndex = selectedHops.indexOf(node.id)
                  const isSelected = hopIndex >= 0
                  const delay = delayMap[node.id]
                  const region = detectNodeRegion(node.name)
                  const isXray =
                    node.engineHint === 'xray' ||
                    node.protocol.toLowerCase() === 'vless'
                  const engineStripeColor = isXray
                    ? theme.palette.secondary.main
                    : node.engineHint === 'both'
                      ? theme.palette.info.main
                      : theme.palette.primary.main
                  const bars = formatSignalBars(delay)
                  const delayColorKey = latencyBadgeColor(delay)
                  const signalColor =
                    delayColorKey === 'success'
                      ? theme.palette.success.main
                      : delayColorKey === 'warning'
                        ? theme.palette.warning.main
                        : delayColorKey === 'error'
                          ? theme.palette.error.main
                          : theme.palette.text.disabled

                  return (
                    <Paper
                      key={node.id}
                      elevation={0}
                      onClick={() => onSelectNode(node.id)}
                      onDoubleClick={() => onDoubleClickNode(node.id)}
                      sx={{
                        position: 'relative',
                        overflow: 'hidden',
                        p: 1.3,
                        pl: 1.75,
                        borderRadius: 2,
                        cursor: 'pointer',
                        userSelect: 'none',
                        border: '1px solid',
                        borderColor: isSelected
                          ? alpha(engineStripeColor, 0.78)
                          : 'divider',
                        bgcolor: isSelected
                          ? alpha(engineStripeColor, isDark ? 0.13 : 0.06)
                          : alpha(
                              theme.palette.background.default,
                              isDark ? 0.45 : 0.6,
                            ),
                        transition:
                          'border-color 0.15s ease, background-color 0.15s ease',
                        '&:hover': {
                          borderColor: engineStripeColor,
                          '& .omni-chain-actions': {
                            opacity: 1,
                          },
                        },
                      }}
                    >
                      {/* 3px Left Engine Identity Stripe */}
                      <Box
                        sx={{
                          position: 'absolute',
                          left: 0,
                          top: 0,
                          bottom: 0,
                          width: 3,
                          bgcolor: engineStripeColor,
                        }}
                      />

                      <Stack spacing={0.65}>
                        <Stack
                          direction="row"
                          spacing={0.75}
                          sx={{
                            justifyContent: 'space-between',
                            alignItems: 'center',
                          }}
                        >
                          <Stack
                            direction="row"
                            spacing={0.7}
                            sx={{ alignItems: 'center', minWidth: 0 }}
                          >
                            {isSelected ? (
                              <CheckCircleRoundedIcon
                                sx={{
                                  fontSize: 16,
                                  color: engineStripeColor,
                                  flexShrink: 0,
                                }}
                              />
                            ) : (
                              <Box
                                sx={{
                                  width: 13,
                                  height: 13,
                                  borderRadius: '50%',
                                  border: '1.5px solid',
                                  borderColor: 'text.disabled',
                                  flexShrink: 0,
                                }}
                              />
                            )}
                            <Typography
                              component="span"
                              sx={{ fontSize: 13, lineHeight: 1, flexShrink: 0 }}
                            >
                              {region.flag}
                            </Typography>
                            <Tooltip
                              title={`${node.name}（双击直接接通）`}
                              enterDelay={450}
                            >
                              <Typography
                                variant="body2"
                                noWrap
                                sx={{ fontWeight: isSelected ? 700 : 600 }}
                              >
                                {node.name}
                              </Typography>
                            </Tooltip>
                          </Stack>

                          <Stack
                            direction="row"
                            spacing={0.5}
                            sx={{ alignItems: 'center', flexShrink: 0 }}
                          >
                            {isSelected && topology === 'chain' && (
                              <Chip
                                size="small"
                                color={hopIndex === 0 ? 'primary' : 'warning'}
                                label={
                                  hopIndex === 0
                                    ? '#1 前置'
                                    : `#${hopIndex + 1} 落地`
                                }
                                sx={{ height: 19, fontSize: 10.5 }}
                              />
                            )}
                            {delay && (
                              <Tooltip
                                title={
                                  delay.healthy && delay.delayMs > 0
                                    ? `真连接延迟 ${delay.delayMs} ms`
                                    : `测速状态：${delay.errorCode ?? 'UNKNOWN'}`
                                }
                              >
                                <Stack
                                  direction="row"
                                  spacing={0.45}
                                  sx={{ alignItems: 'center' }}
                                >
                                  <SignalStrengthBars
                                    bars={bars}
                                    color={signalColor}
                                  />
                                  <Typography
                                    variant="caption"
                                    className="omni-mono"
                                    sx={{
                                      fontWeight: 700,
                                      fontSize: 11,
                                      color: signalColor,
                                    }}
                                  >
                                    {delay.healthy && delay.delayMs > 0
                                      ? `${delay.delayMs}ms`
                                      : formatPingErrorLabel(delay)}
                                  </Typography>
                                </Stack>
                              </Tooltip>
                            )}
                            <Tooltip title="分享二维码与 URI">
                              <IconButton
                                size="small"
                                onClick={(e) => {
                                  e.stopPropagation()
                                  onShareQr(node)
                                }}
                                sx={{ width: 22, height: 22 }}
                              >
                                <QrCode2RoundedIcon sx={{ fontSize: 14.5 }} />
                              </IconButton>
                            </Tooltip>
                          </Stack>
                        </Stack>

                        <Stack
                          direction="row"
                          spacing={0.75}
                          sx={{
                            justifyContent: 'space-between',
                            alignItems: 'center',
                          }}
                        >
                          <Tooltip
                            title={`接入端点：${node.server}:${node.port}`}
                            placement="bottom-start"
                          >
                            <Stack
                              direction="row"
                              spacing={0.5}
                              sx={{ alignItems: 'center', minWidth: 0 }}
                            >
                              <Chip
                                size="small"
                                variant="outlined"
                                className="omni-mono"
                                label={node.protocol.toUpperCase()}
                                sx={{
                                  height: 17,
                                  fontSize: 9.5,
                                  '& .MuiChip-label': { px: 0.65 },
                                }}
                              />
                              {isXray && (
                                <Chip
                                  size="small"
                                  color="secondary"
                                  variant="outlined"
                                  label="Xray"
                                  sx={{
                                    height: 17,
                                    fontSize: 9.5,
                                    '& .MuiChip-label': { px: 0.6 },
                                  }}
                                />
                              )}
                              {node.declaredInsecureTls && (
                                <Chip
                                  size="small"
                                  variant="outlined"
                                  color={
                                    allowInsecureTls ? 'warning' : 'default'
                                  }
                                  label="自签TLS"
                                  sx={{
                                    height: 17,
                                    fontSize: 9.5,
                                    '& .MuiChip-label': { px: 0.6 },
                                  }}
                                />
                              )}
                            </Stack>
                          </Tooltip>

                          {topology === 'chain' && (
                            <Stack
                              direction="row"
                              spacing={0.4}
                              className="omni-chain-actions"
                              sx={{
                                opacity: isSelected ? 1 : 0.72,
                                transition: 'opacity 0.15s ease',
                                flexShrink: 0,
                              }}
                            >
                              <Chip
                                size="small"
                                clickable
                                variant={hopIndex === 0 ? 'filled' : 'outlined'}
                                color={hopIndex === 0 ? 'primary' : 'default'}
                                label="设为 #1"
                                onClick={(e) => {
                                  e.stopPropagation()
                                  onAssignChainRole(node.id, 'relay')
                                }}
                                sx={{ height: 18, fontSize: 10 }}
                              />
                              <Chip
                                size="small"
                                clickable
                                variant={hopIndex === 1 ? 'filled' : 'outlined'}
                                color={hopIndex === 1 ? 'warning' : 'default'}
                                label="设为 #2"
                                onClick={(e) => {
                                  e.stopPropagation()
                                  onAssignChainRole(node.id, 'exit')
                                }}
                                sx={{ height: 18, fontSize: 10 }}
                              />
                            </Stack>
                          )}
                        </Stack>
                      </Stack>
                    </Paper>
                  )
                })}
              </Box>
            )}

            {/* Collapsible Incompatible Nodes Footer Drawer */}
            {incompatibleNodes.length > 0 && (
              <Box
                sx={{
                  pt: 0.5,
                  borderTop: '1px dashed',
                  borderColor: 'divider',
                }}
              >
                <Stack
                  direction="row"
                  sx={{
                    justifyContent: 'space-between',
                    alignItems: 'center',
                  }}
                >
                  <Typography variant="caption" color="text.secondary">
                    已自动收纳 {incompatibleNodes.length}{' '}
                    个当前网络环境暂不可用的节点（如纯 IPv6 / 受限协议）
                  </Typography>
                  <Button
                    size="small"
                    variant="text"
                    endIcon={
                      showIncompatible ? (
                        <ExpandLessRoundedIcon fontSize="small" />
                      ) : (
                        <ExpandMoreRoundedIcon fontSize="small" />
                      )
                    }
                    onClick={() => setShowIncompatible((prev) => !prev)}
                    sx={{ fontSize: 11.5, py: 0.25 }}
                  >
                    {showIncompatible ? '收起' : '查看原因'}
                  </Button>
                </Stack>
                <Collapse in={showIncompatible}>
                  <Stack
                    direction="row"
                    spacing={0.75}
                    sx={{ pt: 1, flexWrap: 'wrap', rowGap: 0.75 }}
                  >
                    {incompatibleNodes.map((item) => (
                      <Tooltip
                        key={item.id}
                        title={`${item.protocol.toUpperCase()} · ${item.server}:${item.port} · ${item.rejection ?? ''}`}
                      >
                        <Chip
                          size="small"
                          variant="outlined"
                          label={`${item.name} · ${item.rejection ?? '不受支持'}`}
                          sx={{
                            opacity: 0.68,
                            height: 22,
                            fontSize: 10.5,
                          }}
                        />
                      </Tooltip>
                    ))}
                  </Stack>
                </Collapse>
              </Box>
            )}
          </Stack>
        )}
      </Paper>
    </Stack>
  )
}
