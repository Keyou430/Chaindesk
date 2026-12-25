import ArrowBackRoundedIcon from '@mui/icons-material/ArrowBackRounded'
import OpenInNewRoundedIcon from '@mui/icons-material/OpenInNewRounded'
import PlayCircleOutlineRoundedIcon from '@mui/icons-material/PlayCircleOutlineRounded'
import PublicRoundedIcon from '@mui/icons-material/PublicRounded'
import ScienceRoundedIcon from '@mui/icons-material/ScienceRounded'
import SwapVertRoundedIcon from '@mui/icons-material/SwapVertRounded'
import {
  Alert,
  Box,
  Button,
  Chip,
  LinearProgress,
  Paper,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import { alpha, useTheme } from '@mui/material/styles'
import { useMemo, useState } from 'react'
import { useNavigate } from 'react-router'

import { BasePage } from '@/components/base'
import {
  deriveShieldGear,
  formatEngineModeLabel,
  formatShieldGearMeta,
  partitionSubscriptionNodes,
} from '@/components/omni-studio/helpers'
import { ShieldRadarCard } from '@/components/omni-studio/shield-radar-card'
import {
  patchStudioStore,
  useStudioStore,
} from '@/components/omni-studio/studio-store'
import { useConnectionData } from '@/hooks/use-connection-data'
import { useTrafficData } from '@/hooks/use-traffic-data'
import { useVisibility } from '@/hooks/use-visibility'
import type { OmniNode } from '@/services/bindings'
import {
  omniAuditEnvironment,
  omniPrecheckCandidateUnlock,
  omniProbeUnlock,
  omniRepairLegacyDnsConfig,
} from '@/services/cmds'
import { errorDetail } from '@/services/notice-service'
import { useOmniSession } from '@/store/app-store-context'
import parseTraffic from '@/utils/parse-traffic'

const OmniShieldLivePage = () => {
  const theme = useTheme()
  const isDark = theme.palette.mode !== 'light'
  const navigate = useNavigate()
  const pageVisible = useVisibility()
  const studio = useStudioStore()
  const sessionStatus = useOmniSession() ?? {
    phase: 'disconnected',
    revision: 0,
  }
  const isConnected = sessionStatus.phase === 'connected'

  const {
    response: { data: connections },
  } = useConnectionData({ enabled: pageVisible && isConnected })
  const {
    response: { data: traffic },
  } = useTrafficData({ enabled: pageVisible && isConnected })

  const [customProbeSocksAddr, setCustomProbeSocksAddr] = useState<
    string | null
  >(null)
  const probeSocksAddr =
    customProbeSocksAddr ??
    (sessionStatus.mixedPort
      ? `127.0.0.1:${sessionStatus.mixedPort}`
      : '127.0.0.1:7897')
  const [runningAudit, setRunningAudit] = useState(false)
  const [repairingDns, setRepairingDns] = useState(false)
  const [probingUnlock, setProbingUnlock] = useState(false)
  const [statusMessage, setStatusMessage] = useState<string | null>(null)
  const [errorMessage, setErrorMessage] = useState<string | null>(null)

  const { cleanNodes } = useMemo(
    () => partitionSubscriptionNodes(studio.nodes),
    [studio.nodes],
  )
  const selectedHopNodes = useMemo(
    () =>
      studio.selectedHops
        .map((id) => cleanNodes.find((n) => n.id === id))
        .filter((n): n is OmniNode => Boolean(n)),
    [cleanNodes, studio.selectedHops],
  )

  const shieldGear = deriveShieldGear({
    enableSystemProxy: studio.enableSystemProxy,
    enableTunMode: studio.enableTunMode,
    enableUdp: studio.enableUdp,
    blockQuic: studio.blockQuic,
  })
  const gearMeta = formatShieldGearMeta(shieldGear)

  const [upRate, upUnit] = parseTraffic(traffic?.up ?? 0)
  const [downRate, downUnit] = parseTraffic(traffic?.down ?? 0)
  const [upTotal, upTotalUnit] = parseTraffic(connections?.uploadTotal ?? 0)
  const [downTotal, downTotalUnit] = parseTraffic(
    connections?.downloadTotal ?? 0,
  )
  const activeConns = connections?.activeConnections ?? []

  const auditTargetAddr =
    customProbeSocksAddr?.trim() ||
    (isConnected && sessionStatus.mixedPort
      ? `127.0.0.1:${sessionStatus.mixedPort}`
      : null)

  const handleRunEnvironmentAudit = async () => {
    setRunningAudit(true)
    setErrorMessage(null)
    try {
      const report = await omniAuditEnvironment(auditTargetAddr)
      patchStudioStore({ auditReport: report })
      setStatusMessage(
        `6 维防泄漏体检完成：综合护盾评分 ${report.score} 分`,
      )
    } catch (err) {
      setErrorMessage(errorDetail(err))
    } finally {
      setRunningAudit(false)
    }
  }

  const handleRepairLegacyDns = async () => {
    setRepairingDns(true)
    setErrorMessage(null)
    try {
      const repaired = await omniRepairLegacyDnsConfig()
      setStatusMessage(
        repaired
          ? '已备份旧版 dns_config.yaml 为 .bak 并写入防泄漏加密 DNS 模板'
          : '当前 dns_config.yaml 已符合防泄漏规范，无需额外修复',
      )
      const report = await omniAuditEnvironment(auditTargetAddr)
      patchStudioStore({ auditReport: report })
    } catch (err) {
      setErrorMessage(errorDetail(err))
    } finally {
      setRepairingDns(false)
    }
  }

  const handleCopyAuditSummary = async () => {
    if (!studio.auditReport) return
    try {
      await navigator.clipboard.writeText(studio.auditReport.summaryText)
      setStatusMessage('已复制《网络与 AI 环境体检报告》到剪贴板')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handlePrecheckCandidateSandbox = async () => {
    if (selectedHopNodes.length === 0) {
      setErrorMessage('请先在链路台选择候选节点后再执行隔离沙箱预检')
      return
    }
    setProbingUnlock(true)
    setErrorMessage(null)
    try {
      const res = await omniPrecheckCandidateUnlock({
        topology: studio.topology,
        hops: selectedHopNodes,
        exit:
          studio.topology === 'chain' && studio.exitHost.trim()
            ? {
                host: studio.exitHost.trim(),
                port: Number.parseInt(studio.exitPort, 10) || 1080,
                username: studio.exitUsername,
                password: studio.exitPassword,
              }
            : undefined,
        preset: studio.preset,
        enableUdp: studio.enableUdp,
        blockQuic: studio.blockQuic,
        allowInsecureTls: studio.allowInsecureTls,
        antiDpi: {
          enableFragment: studio.enableFragment,
          fragmentPackets: studio.fragmentPackets,
          fragmentLength: studio.fragmentLength,
          fragmentDelay: studio.fragmentDelay,
          enableNoise: studio.enableNoise,
          enableMux: studio.enableMux,
        },
      })
      patchStudioStore({ unlockResults: res.unlockResults })
      setStatusMessage(
        `隔离沙箱预检完成：${formatEngineModeLabel(res.engineMode)}${res.observedIpv4 ? ` · 观测出口 IPv4: ${res.observedIpv4}` : ''} · 耗时 ${res.elapsedMs}ms`,
      )
    } catch (err) {
      setErrorMessage(errorDetail(err))
    } finally {
      setProbingUnlock(false)
    }
  }

  const handleProbeLocalUnlock = async () => {
    setProbingUnlock(true)
    setErrorMessage(null)
    try {
      const res = await omniProbeUnlock(probeSocksAddr.trim())
      patchStudioStore({ unlockResults: res })
      setStatusMessage(`已完成本地端口 (${probeSocksAddr.trim()}) 解锁探测`)
    } catch (err) {
      setErrorMessage(errorDetail(err))
    } finally {
      setProbingUnlock(false)
    }
  }

  return (
    <BasePage
      title="观测与防泄漏体检"
      header={
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <Chip
            size="small"
            color={isConnected ? 'success' : 'default'}
            variant={isConnected ? 'filled' : 'outlined'}
            className="omni-mono"
            label={
              isConnected
                ? `LIVE · ↑ ${upRate}${upUnit}/s · ↓ ${downRate}${downUnit}/s`
                : 'STANDBY'
            }
          />
          <Button
            size="small"
            variant="outlined"
            startIcon={<ArrowBackRoundedIcon fontSize="small" />}
            onClick={() => void navigate('/')}
          >
            返回链路台
          </Button>
        </Stack>
      }
    >
      <Stack spacing={2} sx={{ pb: 4 }}>
        {statusMessage && (
          <Alert severity="success" onClose={() => setStatusMessage(null)}>
            {statusMessage}
          </Alert>
        )}
        {errorMessage && (
          <Alert severity="error" onClose={() => setErrorMessage(null)}>
            {errorMessage}
          </Alert>
        )}

        <Box
          sx={{
            display: 'grid',
            gridTemplateColumns: {
              xs: '1fr',
              lg: 'minmax(0, 1.15fr) minmax(0, 1fr)',
            },
            gap: 2,
            alignItems: 'start',
          }}
        >
          {/* Left Column: 6-Dimension Anti-Leak Shield Radar + Current Optical Summary */}
          <Stack spacing={2}>
            <ShieldRadarCard
              auditReport={studio.auditReport}
              runningAudit={runningAudit}
              repairingDns={repairingDns}
              onRunAudit={() => void handleRunEnvironmentAudit()}
              onRepairLegacyDns={() => void handleRepairLegacyDns()}
              onCopySummary={() => void handleCopyAuditSummary()}
            />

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
                  spacing={1}
                  sx={{ alignItems: 'center', justifyContent: 'space-between' }}
                >
                  <Stack
                    direction="row"
                    spacing={0.75}
                    sx={{ alignItems: 'center' }}
                  >
                    <PublicRoundedIcon color="primary" fontSize="small" />
                    <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                      当前装填光路与护盾快照
                    </Typography>
                  </Stack>
                  <Chip
                    size="small"
                    variant="outlined"
                    color={studio.topology === 'chain' ? 'warning' : 'primary'}
                    label={
                      studio.topology === 'chain'
                        ? '两跳链式纯净落地'
                        : '单跳高速直达'
                    }
                  />
                </Stack>

                <Box
                  sx={{
                    display: 'grid',
                    gridTemplateColumns: { xs: '1fr', sm: 'repeat(2, 1fr)' },
                    gap: 1,
                  }}
                >
                  <Box
                    sx={{
                      p: 1.25,
                      borderRadius: 2,
                      border: '1px solid',
                      borderColor: 'divider',
                      bgcolor: alpha(
                        theme.palette.background.default,
                        isDark ? 0.45 : 0.6,
                      ),
                    }}
                  >
                    <Typography variant="caption" color="text.secondary">
                      护盾档位与分流
                    </Typography>
                    <Typography variant="body2" sx={{ fontWeight: 700 }}>
                      {gearMeta.title}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {studio.preset === 'chinaDirect'
                        ? '国内直连 / 海外代理'
                        : '全流量全局代理'}
                    </Typography>
                  </Box>

                  <Box
                    sx={{
                      p: 1.25,
                      borderRadius: 2,
                      border: '1px solid',
                      borderColor: 'divider',
                      bgcolor: alpha(
                        theme.palette.background.default,
                        isDark ? 0.45 : 0.6,
                      ),
                    }}
                  >
                    <Typography variant="caption" color="text.secondary">
                      #1 前置节点 & 观测出口
                    </Typography>
                    <Typography variant="body2" noWrap sx={{ fontWeight: 700 }}>
                      {selectedHopNodes[0]?.name ?? '未选择候选节点'}
                    </Typography>
                    <Typography
                      variant="caption"
                      color="text.secondary"
                      className="omni-mono"
                    >
                      {sessionStatus.observedIpv4
                        ? `出口 IPv4: ${sessionStatus.observedIpv4}`
                        : studio.topology === 'chain' && studio.exitHost.trim()
                          ? `#2 落地: ${studio.exitLabel.trim() || studio.exitHost.trim()}`
                          : '待连接观测'}
                    </Typography>
                  </Box>
                </Box>
              </Stack>
            </Paper>
          </Stack>

          {/* Right Column: AI / Streaming Sandbox Unlock Precheck + Live Connections */}
          <Stack spacing={2}>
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
                <Stack
                  direction="row"
                  spacing={1}
                  sx={{ justifyContent: 'space-between', alignItems: 'center' }}
                >
                  <Stack
                    direction="row"
                    spacing={0.75}
                    sx={{ alignItems: 'center' }}
                  >
                    <ScienceRoundedIcon color="secondary" fontSize="small" />
                    <Box>
                      <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                        AI / 流媒体隔离沙箱解锁预检
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        无需切系统代理即可在独立双核沙箱中验证 Claude / ChatGPT /
                        Netflix 可用性
                      </Typography>
                    </Box>
                  </Stack>
                </Stack>

                <Stack
                  direction={{ xs: 'column', sm: 'row' }}
                  spacing={1}
                  sx={{ alignItems: { xs: 'stretch', sm: 'center' } }}
                >
                  <Button
                    variant="contained"
                    color="secondary"
                    disableElevation
                    disabled={probingUnlock || selectedHopNodes.length === 0}
                    startIcon={<PlayCircleOutlineRoundedIcon />}
                    onClick={() => void handlePrecheckCandidateSandbox()}
                    sx={{ flex: 1 }}
                  >
                    {probingUnlock ? '沙箱预检中...' : '沙箱预检候选光路'}
                  </Button>
                  <TextField
                    size="small"
                    value={probeSocksAddr}
                    onChange={(e) => setCustomProbeSocksAddr(e.target.value)}
                    placeholder="127.0.0.1:7897"
                    sx={{ width: { xs: '100%', sm: 155 } }}
                  />
                  <Button
                    variant="outlined"
                    disabled={probingUnlock}
                    onClick={() => void handleProbeLocalUnlock()}
                    sx={{ flexShrink: 0 }}
                  >
                    探测本地端口
                  </Button>
                </Stack>

                {probingUnlock && <LinearProgress color="secondary" />}

                {studio.unlockResults.length === 0 ? (
                  <Box
                    sx={{
                      py: 2.5,
                      px: 2,
                      borderRadius: 2,
                      border: '1px dashed',
                      borderColor: 'divider',
                      textAlign: 'center',
                    }}
                  >
                    <Typography variant="caption" color="text.secondary">
                      点击「沙箱预检候选光路」可在接管系统网络前测试目标出口对各大
                      AI 平台与流媒体的解锁状态。
                    </Typography>
                  </Box>
                ) : (
                  <Box
                    sx={{
                      display: 'grid',
                      gridTemplateColumns: {
                        xs: '1fr',
                        sm: 'repeat(2, minmax(0, 1fr))',
                      },
                      gap: 1,
                    }}
                  >
                    {studio.unlockResults.map((item) => {
                      const colorKey =
                        item.status === 'unlocked'
                          ? 'success'
                          : item.status === 'restricted'
                            ? 'warning'
                            : 'error'
                      return (
                        <Box
                          key={item.service}
                          sx={{
                            p: 1.15,
                            borderRadius: 2,
                            border: '1px solid',
                            borderColor: 'divider',
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'space-between',
                            gap: 1,
                          }}
                        >
                          <Box sx={{ minWidth: 0 }}>
                            <Typography
                              variant="body2"
                              noWrap
                              sx={{ fontWeight: 700 }}
                            >
                              {item.service}
                            </Typography>
                            <Typography
                              variant="caption"
                              color="text.secondary"
                              className="omni-mono"
                              noWrap
                            >
                              {item.region || '--'} · {item.latencyMs}ms
                            </Typography>
                          </Box>
                          <Chip
                            size="small"
                            color={colorKey}
                            variant="outlined"
                            className="omni-mono"
                            label={item.status.toUpperCase()}
                            sx={{ height: 20, fontSize: 10 }}
                          />
                        </Box>
                      )
                    })}
                  </Box>
                )}
              </Stack>
            </Paper>

            {/* Real-Time Active Connections Stream Card */}
            <Paper
              elevation={0}
              sx={{
                p: 2,
                borderRadius: 2.5,
                border: '1px solid',
                borderColor: 'divider',
              }}
            >
              <Stack spacing={1.35}>
                <Stack
                  direction="row"
                  spacing={1}
                  sx={{
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    flexWrap: 'wrap',
                  }}
                >
                  <Stack
                    direction="row"
                    spacing={0.75}
                    sx={{ alignItems: 'center' }}
                  >
                    <SwapVertRoundedIcon color="info" fontSize="small" />
                    <Box>
                      <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                        实时活跃连接流 ({activeConns.length})
                      </Typography>
                      <Typography
                        variant="caption"
                        color="text.secondary"
                        className="omni-mono"
                      >
                        累计 ↑ {upTotal} {upTotalUnit} · ↓ {downTotal}{' '}
                        {downTotalUnit}
                      </Typography>
                    </Box>
                  </Stack>

                  <Button
                    size="small"
                    variant="outlined"
                    endIcon={<OpenInNewRoundedIcon fontSize="small" />}
                    onClick={() => void navigate('/connections')}
                  >
                    完整连接控制台
                  </Button>
                </Stack>

                {!isConnected ? (
                  <Box
                    sx={{
                      py: 2.5,
                      textAlign: 'center',
                      borderRadius: 2,
                      border: '1px dashed',
                      borderColor: 'divider',
                    }}
                  >
                    <Typography variant="caption" color="text.secondary">
                      当前未启动会话；接通光路后可在此实时监控每一个进程的分流去向。
                    </Typography>
                  </Box>
                ) : activeConns.length === 0 ? (
                  <Box
                    sx={{
                      py: 2.5,
                      textAlign: 'center',
                      borderRadius: 2,
                      border: '1px dashed',
                      borderColor: 'divider',
                    }}
                  >
                    <Typography variant="caption" color="text.secondary">
                      会话已就绪，当前暂无活跃连接流。
                    </Typography>
                  </Box>
                ) : (
                  <Stack
                    spacing={0.75}
                    sx={{ maxHeight: 280, overflowY: 'auto', pr: 0.5 }}
                  >
                    {activeConns.slice(0, 10).map((conn) => {
                      const targetHost =
                        conn.metadata.host ||
                        conn.metadata.destinationIP ||
                        'unknown'
                      const chainText = [...conn.chains].reverse().join(' → ')
                      return (
                        <Box
                          key={conn.id}
                          sx={{
                            px: 1.25,
                            py: 0.85,
                            borderRadius: 1.75,
                            border: '1px solid',
                            borderColor: 'divider',
                            bgcolor: alpha(
                              theme.palette.background.default,
                              isDark ? 0.4 : 0.55,
                            ),
                          }}
                        >
                          <Stack
                            direction="row"
                            spacing={1}
                            sx={{
                              justifyContent: 'space-between',
                              alignItems: 'center',
                            }}
                          >
                            <Typography
                              variant="caption"
                              className="omni-mono"
                              noWrap
                              sx={{ fontWeight: 700, minWidth: 0 }}
                            >
                              {targetHost}:{conn.metadata.destinationPort}
                            </Typography>
                            <Chip
                              size="small"
                              variant="outlined"
                              label={conn.metadata.network.toUpperCase()}
                              sx={{ height: 17, fontSize: 9.5 }}
                            />
                          </Stack>
                          <Typography
                            variant="caption"
                            color="text.secondary"
                            noWrap
                            sx={{ display: 'block', fontSize: 10.5 }}
                          >
                            {conn.metadata.process
                              ? `${conn.metadata.process} · `
                              : ''}
                            {chainText || conn.rule}
                          </Typography>
                        </Box>
                      )
                    })}
                  </Stack>
                )}
              </Stack>
            </Paper>
          </Stack>
        </Box>
      </Stack>
    </BasePage>
  )
}

export default OmniShieldLivePage
