import ContentCopyRoundedIcon from '@mui/icons-material/ContentCopyRounded'
import SecurityRoundedIcon from '@mui/icons-material/SecurityRounded'
import {
  Alert,
  Box,
  Button,
  Chip,
  LinearProgress,
  Paper,
  Stack,
  Typography,
} from '@mui/material'
import { alpha, useTheme } from '@mui/material/styles'
import { useState } from 'react'

import type { OmniEnvironmentAuditReport } from '@/services/bindings'

interface ShieldRadarCardProps {
  auditReport: OmniEnvironmentAuditReport | null
  runningAudit: boolean
  repairingDns: boolean
  onRunAudit: () => void
  onRepairLegacyDns: () => void
  onCopySummary: () => void
}

function polarToCartesian(
  cx: number,
  cy: number,
  r: number,
  angleDeg: number,
) {
  const rad = ((angleDeg - 90) * Math.PI) / 180
  return {
    x: cx + r * Math.cos(rad),
    y: cy + r * Math.sin(rad),
  }
}

function describeArc(
  cx: number,
  cy: number,
  r: number,
  startAngle: number,
  endAngle: number,
): string {
  const start = polarToCartesian(cx, cy, r, endAngle)
  const end = polarToCartesian(cx, cy, r, startAngle)
  const largeArcFlag = endAngle - startAngle <= 180 ? '0' : '1'
  return `M ${start.x.toFixed(2)} ${start.y.toFixed(2)} A ${r} ${r} 0 ${largeArcFlag} 0 ${end.x.toFixed(2)} ${end.y.toFixed(2)}`
}

const DEFAULT_SEGMENTS = [
  'runtime',
  'legacy-dns',
  'conflicts',
  'ipv6',
  'exit-ipv4',
  'ai-api',
]

export const ShieldRadarCard = ({
  auditReport,
  runningAudit,
  repairingDns,
  onRunAudit,
  onRepairLegacyDns,
  onCopySummary,
}: ShieldRadarCardProps) => {
  const theme = useTheme()
  const [focusedCheckId, setFocusedCheckId] = useState<string | null>(null)

  const checks = auditReport?.checks ?? []
  const ratingColor =
    auditReport?.rating === 'low_risk'
      ? theme.palette.success.main
      : auditReport?.rating === 'medium_risk'
        ? theme.palette.warning.main
        : auditReport?.rating === 'high_risk'
          ? theme.palette.error.main
          : theme.palette.text.secondary

  const ratingLabel = auditReport
    ? auditReport.rating === 'low_risk'
      ? '低风险'
      : auditReport.rating === 'medium_risk'
        ? '中危'
        : '高危'
    : '待检测'

  return (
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
          spacing={1.25}
          sx={{ justifyContent: 'space-between', alignItems: 'center' }}
        >
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
            <SecurityRoundedIcon color="primary" fontSize="small" />
            <Box>
              <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                防泄漏护盾体检 (6 维雷达)
              </Typography>
              <Typography variant="caption" color="text.secondary">
                DNS / IPv6 / QUIC-853 / 冲突进程 / AI 握手
              </Typography>
            </Box>
          </Stack>

          <Stack direction="row" spacing={0.75} sx={{ flexShrink: 0 }}>
            {auditReport && (
              <Button
                size="small"
                variant="outlined"
                startIcon={<ContentCopyRoundedIcon fontSize="small" />}
                onClick={onCopySummary}
              >
                复制简报
              </Button>
            )}
            <Button
              size="small"
              variant="contained"
              disableElevation
              disabled={runningAudit}
              onClick={onRunAudit}
            >
              {runningAudit ? '体检中...' : '一键体检'}
            </Button>
          </Stack>
        </Stack>

        {runningAudit && <LinearProgress sx={{ borderRadius: 1 }} />}

        {/* 6-Arc SVG Shield Radar + Summary Metrics */}
        <Stack
          direction={{ xs: 'column', sm: 'row' }}
          spacing={2}
          sx={{
            alignItems: 'center',
            p: 1.5,
            borderRadius: 2,
            bgcolor: alpha(theme.palette.background.default, 0.55),
            border: '1px solid',
            borderColor: 'divider',
          }}
        >
          <Box sx={{ position: 'relative', width: 122, height: 122, flexShrink: 0 }}>
            <svg width="122" height="122" viewBox="0 0 122 122">
              <circle
                cx="61"
                cy="61"
                r="42"
                fill="none"
                stroke={alpha(theme.palette.text.secondary, 0.14)}
                strokeWidth="1"
                strokeDasharray="3 3"
              />
              {(checks.length === 6 ? checks : DEFAULT_SEGMENTS).map(
                (entry, idx) => {
                  const start = idx * 60 + 5
                  const end = start + 50
                  const checkItem =
                    typeof entry === 'string' ? null : entry
                  const checkId =
                    typeof entry === 'string' ? entry : entry.id
                  const segColor = !checkItem
                    ? alpha(theme.palette.text.secondary, 0.25)
                    : checkItem.status === 'pass'
                      ? theme.palette.success.main
                      : checkItem.status === 'warn'
                        ? theme.palette.warning.main
                        : theme.palette.error.main
                  const isFocused = focusedCheckId === checkId
                  return (
                    <path
                      key={checkId}
                      d={describeArc(61, 61, 50, start, end)}
                      fill="none"
                      stroke={segColor}
                      strokeWidth={isFocused ? 9.5 : 7}
                      strokeLinecap="round"
                      style={{
                        cursor: checkItem ? 'pointer' : 'default',
                        transition: 'stroke-width 0.15s ease',
                      }}
                      onClick={() => {
                        if (checkItem) {
                          setFocusedCheckId((prev) =>
                            prev === checkItem.id ? null : checkItem.id,
                          )
                        }
                      }}
                    />
                  )
                },
              )}
            </svg>
            <Box
              sx={{
                position: 'absolute',
                inset: 0,
                display: 'flex',
                flexDirection: 'column',
                alignItems: 'center',
                justifyContent: 'center',
                pointerEvents: 'none',
              }}
            >
              <Typography
                variant="h5"
                className="omni-mono"
                sx={{ fontWeight: 800, lineHeight: 1.05, color: ratingColor }}
              >
                {auditReport ? auditReport.score : '--'}
              </Typography>
              <Typography
                variant="caption"
                sx={{ fontSize: 10.5, fontWeight: 700, color: ratingColor }}
              >
                {ratingLabel}
              </Typography>
            </Box>
          </Box>

          <Stack spacing={0.75} sx={{ flex: 1, minWidth: 0, width: '100%' }}>
            <Stack
              direction="row"
              spacing={0.75}
              sx={{ flexWrap: 'wrap', rowGap: 0.75 }}
            >
              <Chip
                size="small"
                variant="outlined"
                color={auditReport?.tunActive ? 'success' : 'default'}
                label={
                  auditReport?.tunActive ? 'TUN 已接管' : 'TUN 未开启'
                }
              />
              {auditReport?.proxyIpv4 && (
                <Chip
                  size="small"
                  variant="outlined"
                  className="omni-mono"
                  label={`出口 ${auditReport.proxyIpv4}`}
                />
              )}
            </Stack>
            <Typography variant="caption" color="text.secondary">
              {auditReport
                ? `最近检测：${auditReport.checkedAt} · 点击左侧任意弧段可定位对应检查项。`
                : '点击右上角「一键体检」即可运行 6 维网络与 AI 防泄漏实测。'}
            </Typography>
          </Stack>
        </Stack>

        {auditReport?.legacyDnsConfig && (
          <Alert
            severity="warning"
            action={
              <Button
                color="inherit"
                size="small"
                disabled={repairingDns}
                onClick={onRepairLegacyDns}
              >
                {repairingDns ? '修复中...' : '一键修复 DNS'}
              </Button>
            }
          >
            检测到旧版 <code>dns_config.yaml</code>，建议一键备份并替换为防泄漏模板。
          </Alert>
        )}

        {auditReport && auditReport.conflictingProxyProcesses.length > 0 && (
          <Alert severity="warning">
            发现并行代理进程：{auditReport.conflictingProxyProcesses.join('、')}
          </Alert>
        )}

        {checks.length > 0 && (
          <Stack spacing={0.85}>
            {checks.map((chk) => {
              const isPass = chk.status === 'pass'
              const isWarn = chk.status === 'warn'
              const isFocused = focusedCheckId === chk.id
              const accent = isPass
                ? theme.palette.success.main
                : isWarn
                  ? theme.palette.warning.main
                  : theme.palette.error.main

              return (
                <Box
                  key={chk.id}
                  onClick={() =>
                    setFocusedCheckId((prev) =>
                      prev === chk.id ? null : chk.id,
                    )
                  }
                  sx={{
                    p: 1.15,
                    borderRadius: 1.75,
                    cursor: 'pointer',
                    border: '1px solid',
                    borderColor: isFocused
                      ? accent
                      : alpha(accent, isPass ? 0.25 : 0.45),
                    bgcolor: isFocused
                      ? alpha(accent, 0.1)
                      : alpha(accent, 0.03),
                    transition: 'border-color 0.15s ease, background-color 0.15s ease',
                  }}
                >
                  <Stack
                    direction="row"
                    spacing={1}
                    sx={{
                      justifyContent: 'space-between',
                      alignItems: 'center',
                      mb: 0.25,
                    }}
                  >
                    <Typography variant="caption" sx={{ fontWeight: 700 }}>
                      {chk.title}
                    </Typography>
                    <Chip
                      size="small"
                      color={isPass ? 'success' : isWarn ? 'warning' : 'error'}
                      label={isPass ? '通过' : isWarn ? '注意' : '异常'}
                      sx={{ height: 18, fontSize: 10.5 }}
                    />
                  </Stack>
                  <Typography
                    variant="caption"
                    color="text.secondary"
                    sx={{ display: 'block', lineHeight: 1.45 }}
                  >
                    {chk.detail}
                  </Typography>
                </Box>
              )
            })}
          </Stack>
        )}
      </Stack>
    </Paper>
  )
}
