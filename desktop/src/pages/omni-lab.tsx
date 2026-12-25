import ArrowBackRoundedIcon from '@mui/icons-material/ArrowBackRounded'
import CloudSyncRoundedIcon from '@mui/icons-material/CloudSyncRounded'
import CodeRoundedIcon from '@mui/icons-material/CodeRounded'
import DnsRoundedIcon from '@mui/icons-material/DnsRounded'
import GppGoodRoundedIcon from '@mui/icons-material/GppGoodRounded'
import MemoryRoundedIcon from '@mui/icons-material/MemoryRounded'
import OpenInNewRoundedIcon from '@mui/icons-material/OpenInNewRounded'
import TuneRoundedIcon from '@mui/icons-material/TuneRounded'
import {
  Alert,
  Box,
  Button,
  Chip,
  Collapse,
  FormControlLabel,
  Paper,
  Stack,
  Switch,
  TextField,
  Typography,
} from '@mui/material'
import { alpha, useTheme } from '@mui/material/styles'
import { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router'

import { BasePage } from '@/components/base'
import {
  formatEngineModeLabel,
  partitionSubscriptionNodes,
} from '@/components/omni-studio/helpers'
import {
  patchStudioStore,
  useStudioStore,
} from '@/components/omni-studio/studio-store'
import type {
  OmniNode,
  OmniProxyConflictReport,
  OmniSyncPayload,
  OmniSyncPayload_Serialize,
  OmniTunServiceStatus,
  OmniUwpContainer,
  OmniWindowsOptimizationStatus,
} from '@/services/bindings'
import {
  omniCompilePlan,
  omniExportSubscriptionBase64,
  omniPreviewGuardedEnhance,
  omniSaveStudioVault,
  omniSyncOpen,
  omniSyncPullWebdav,
  omniSyncPushWebdav,
  omniSyncSeal,
  omniUpdateSignedRules,
  omniWinDetectProxyConflicts,
  omniWinFlushDns,
  omniWinGetOptimizationStatus,
  omniWinGetTunServiceStatus,
  omniWinInstallTunService,
  omniWinListUwpContainers,
  omniWinRegisterUrlSchemes,
  omniWinSetUwpLoopback,
  omniWinTakeoverProxyConflicts,
  omniWinUninstallTunService,
} from '@/services/cmds'

const OmniCoreLabPage = () => {
  const theme = useTheme()
  const isDark = theme.palette.mode !== 'light'
  const navigate = useNavigate()
  const studio = useStudioStore()

  const [showCompiledPreview, setShowCompiledPreview] = useState(false)
  const [winOptStatus, setWinOptStatus] =
    useState<OmniWindowsOptimizationStatus | null>(null)
  const [tunServiceStatus, setTunServiceStatus] =
    useState<OmniTunServiceStatus | null>(null)
  const [tunServiceBusy, setTunServiceBusy] = useState(false)
  const [conflictReport, setConflictReport] =
    useState<OmniProxyConflictReport | null>(null)
  const [takingOverConflicts, setTakingOverConflicts] = useState(false)
  const [uwpContainers, setUwpContainers] = useState<OmniUwpContainer[]>([])
  const [uwpFilter, setUwpFilter] = useState('')
  const [loadingUwp, setLoadingUwp] = useState(false)

  const [ruleManifestUrl, setRuleManifestUrl] = useState('')
  const [ruleGeoipUrl, setRuleGeoipUrl] = useState('')
  const [ruleGeositeUrl, setRuleGeositeUrl] = useState('')
  const [rulePubKey, setRulePubKey] = useState('')
  const [updatingRules, setUpdatingRules] = useState(false)

  const [syncPassphrase, setSyncPassphrase] = useState('')
  const [syncBundleText, setSyncBundleText] = useState('')
  const [webdavUrl, setWebdavUrl] = useState('')
  const [webdavUser, setWebdavUser] = useState('')
  const [webdavPass, setWebdavPass] = useState('')

  const [statusMessage, setStatusMessage] = useState<string | null>(null)
  const [errorMessage, setErrorMessage] = useState<string | null>(null)

  useEffect(() => {
    void omniWinGetOptimizationStatus()
      .then(setWinOptStatus)
      .catch(() => {})
    void omniWinGetTunServiceStatus()
      .then(setTunServiceStatus)
      .catch(() => {})
    void omniWinDetectProxyConflicts()
      .then(setConflictReport)
      .catch(() => {})
  }, [])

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

  const applyAntiDpiPreset = (
    presetKind: 'off' | 'light_tls' | 'deep_noise' | 'mux',
  ) => {
    if (presetKind === 'off') {
      patchStudioStore({
        enableFragment: false,
        enableNoise: false,
        enableMux: false,
      })
      setStatusMessage('已切换为标准无分片传输预设（返回链路台应用变更即生效）')
    } else if (presetKind === 'light_tls') {
      patchStudioStore({
        enableFragment: true,
        fragmentPackets: 'tlshello',
        fragmentLength: '40-90',
        fragmentDelay: '10-20',
        enableNoise: false,
      })
      setStatusMessage('已启用轻度 TLS ClientHello 分片抗阻断预设')
    } else if (presetKind === 'deep_noise') {
      patchStudioStore({
        enableFragment: true,
        fragmentPackets: '1-3',
        fragmentLength: '30-70',
        fragmentDelay: '15-30',
        enableNoise: true,
      })
      setStatusMessage('已启用深度抗审查预设 (TCP 分片 + UDP FinalMask 噪声)')
    } else {
      patchStudioStore({ enableMux: true })
      setStatusMessage('已启用 Xray Mux.Cool 多路并发复用')
    }
  }

  const handleCompile = async () => {
    setErrorMessage(null)
    setStatusMessage(null)
    if (selectedHopNodes.length === 0) {
      setErrorMessage('请先在链路台选择至少一个有效候选节点')
      return
    }
    try {
      const result = await omniCompilePlan({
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
      patchStudioStore({ compiled: result })
      setShowCompiledPreview(true)
      setStatusMessage(
        `双核配置编译成功：${formatEngineModeLabel(result.engineMode)}`,
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handlePreviewEnhance = async () => {
    if (!studio.compiled?.mihomoConfig) {
      setErrorMessage('请先点击「编译双核预览」后再执行守卫增强校验')
      return
    }
    setErrorMessage(null)
    try {
      const enhanced = await omniPreviewGuardedEnhance(
        studio.compiled.mihomoConfig,
        studio.mergeYaml || null,
        studio.jsScript || null,
        {
          requireFixedExit:
            studio.topology === 'chain' && Boolean(studio.exitHost.trim()),
          allowUdp: studio.enableUdp,
          allowSplitDirect: studio.preset === 'chinaDirect',
          allowInsecureTls: studio.allowInsecureTls,
        },
      )
      patchStudioStore({
        compiled: {
          ...studio.compiled,
          mihomoConfig: enhanced.enhancedJson,
        },
      })
      setShowCompiledPreview(true)
      setStatusMessage('Merge YAML / Boa JS 增强已通过拓扑防篡改守卫校验')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleExportBase64 = async () => {
    try {
      const b64 = await omniExportSubscriptionBase64(cleanNodes)
      await navigator.clipboard.writeText(b64)
      setStatusMessage('已将通用 Base64 节点列表导出至剪贴板')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const buildCurrentSyncPayload = (): OmniSyncPayload => ({
    schemaVersion: 1,
    exportedAt: new Date().toISOString(),
    mode: studio.topology,
    preset: studio.preset,
    selectedHops: studio.selectedHops,
    nodes: cleanNodes,
    exitHost: studio.exitHost,
    exitPort: Number.parseInt(studio.exitPort, 10) || 1080,
    exitUsername: studio.exitUsername,
    exitPassword: studio.exitPassword,
    expectedIpv4: studio.expectedIpv4,
    antiDpi: {
      enableFragment: studio.enableFragment,
      fragmentPackets: studio.fragmentPackets,
      fragmentLength: studio.fragmentLength,
      fragmentDelay: studio.fragmentDelay,
      enableNoise: studio.enableNoise,
      enableMux: studio.enableMux,
    },
    perAppMode: 'off',
    perAppPackages: [],
    enableUdp: studio.enableUdp,
    allowInsecureTls: studio.allowInsecureTls,
  })

  const applySyncedPayload = (payload: OmniSyncPayload_Serialize) => {
    patchStudioStore({
      topology: payload.mode === 'chain' ? 'chain' : 'single',
      preset: payload.preset === 'chinaDirect' ? 'chinaDirect' : 'allProxy',
      nodes: payload.nodes,
      selectedHops: payload.selectedHops,
      allowInsecureTls: Boolean(payload.allowInsecureTls),
      exitHost: payload.exitHost,
      exitPort: String(payload.exitPort || 1080),
      exitUsername: payload.exitUsername,
      exitPassword: payload.exitPassword,
      enableFragment: Boolean(payload.antiDpi?.enableFragment),
      enableNoise: Boolean(payload.antiDpi?.enableNoise),
      enableMux: Boolean(payload.antiDpi?.enableMux),
      fragmentPackets:
        payload.antiDpi?.fragmentPackets || studio.fragmentPackets,
      fragmentLength: payload.antiDpi?.fragmentLength || studio.fragmentLength,
      fragmentDelay: payload.antiDpi?.fragmentDelay || studio.fragmentDelay,
    })
    void omniSaveStudioVault({
      profileName: studio.profileName,
      remoteUrl: studio.remoteUrl,
      detectedFormat: studio.detectedFormat,
      subMeta: studio.subMeta,
      nodes: payload.nodes,
      selectedHops: payload.selectedHops,
    }).catch(() => {})
  }

  const handleSealLocal = async () => {
    setErrorMessage(null)
    try {
      const bundle = await omniSyncSeal(
        buildCurrentSyncPayload(),
        syncPassphrase,
      )
      setSyncBundleText(bundle)
      setStatusMessage('已生成 OMNISYNC1 (Argon2id + AES-256-GCM) 加密同步包')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleOpenLocal = async () => {
    setErrorMessage(null)
    try {
      const opened = await omniSyncOpen(syncBundleText, syncPassphrase)
      applySyncedPayload(opened)
      setStatusMessage('已成功解密并同步至光学链路台')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleWebDavPush = async () => {
    setErrorMessage(null)
    try {
      await omniSyncPushWebdav({
        endpointUrl: webdavUrl.trim(),
        username: webdavUser,
        password: webdavPass,
        passphrase: syncPassphrase,
        payload: buildCurrentSyncPayload(),
      })
      setStatusMessage('已端到端加密推送至 WebDAV')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleWebDavPull = async () => {
    setErrorMessage(null)
    try {
      const opened = await omniSyncPullWebdav({
        endpointUrl: webdavUrl.trim(),
        username: webdavUser,
        password: webdavPass,
        passphrase: syncPassphrase,
      })
      applySyncedPayload(opened)
      setStatusMessage('已从 WebDAV 拉取并解密同步至链路台')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleRefreshWinOpt = async () => {
    setErrorMessage(null)
    try {
      const [snap, svc, conflicts] = await Promise.all([
        omniWinGetOptimizationStatus(),
        omniWinGetTunServiceStatus(),
        omniWinDetectProxyConflicts(),
      ])
      setWinOptStatus(snap)
      setTunServiceStatus(svc)
      setConflictReport(conflicts)
      setStatusMessage(
        `Windows 原生管道就绪：PID ${snap.persistentWorkerPid ?? '-'} · 往返 ${snap.ipcRoundtripUs} µs`,
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleTakeoverProxyConflicts = async () => {
    setTakingOverConflicts(true)
    setErrorMessage(null)
    try {
      const res = await omniWinTakeoverProxyConflicts()
      const [conflicts, svc] = await Promise.all([
        omniWinDetectProxyConflicts().catch(() => null),
        omniWinGetTunServiceStatus().catch(() => null),
      ])
      if (conflicts) setConflictReport(conflicts)
      if (svc) setTunServiceStatus(svc)
      if (res.remainingConflicts.length > 0 || res.needsServiceUpgrade) {
        setErrorMessage(res.message)
      } else {
        setStatusMessage(res.message)
      }
    } catch (err) {
      setErrorMessage(String(err))
    } finally {
      setTakingOverConflicts(false)
    }
  }

  const handleInstallTunService = async () => {
    setTunServiceBusy(true)
    setErrorMessage(null)
    try {
      const next = await omniWinInstallTunService()
      setTunServiceStatus(next)
      if (next.installed && next.running) {
        setStatusMessage(
          `免管理员 TUN 后台服务 (OmniProxyService v${next.version ?? '1.0.0'}) 已安装并运行，日常无需管理员身份启动`,
        )
      } else {
        setErrorMessage(next.detail ?? '后台服务尚未进入运行状态')
      }
    } catch (err) {
      setErrorMessage(String(err))
    } finally {
      setTunServiceBusy(false)
    }
  }

  const handleUninstallTunService = async () => {
    setTunServiceBusy(true)
    setErrorMessage(null)
    try {
      const next = await omniWinUninstallTunService()
      setTunServiceStatus(next)
      setStatusMessage('已停止并卸载 OmniProxyService 免管理员 TUN 后台服务')
    } catch (err) {
      setErrorMessage(String(err))
    } finally {
      setTunServiceBusy(false)
    }
  }

  const handleFlushWinDns = async () => {
    setErrorMessage(null)
    try {
      const ok = await omniWinFlushDns()
      setStatusMessage(
        ok
          ? '已通过原生 dnsapi.dll 秒级清空 Windows DNS 缓存'
          : '当前平台无需执行 Windows DNS 刷新',
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleToggleUrlSchemes = async (enable: boolean) => {
    setErrorMessage(null)
    try {
      const registered = await omniWinRegisterUrlSchemes(enable)
      const snap = await omniWinGetOptimizationStatus()
      setWinOptStatus(snap)
      setStatusMessage(
        registered
          ? '已关联 omniproxy:// · clash:// · v2rayng:// 浏览器一键唤起协议'
          : '已解除当前用户 URL Scheme 协议关联',
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleLoadUwpContainers = async () => {
    setLoadingUwp(true)
    setErrorMessage(null)
    try {
      const list = await omniWinListUwpContainers()
      setUwpContainers(list)
      const snap = await omniWinGetOptimizationStatus()
      setWinOptStatus(snap)
    } catch (err) {
      setErrorMessage(String(err))
    } finally {
      setLoadingUwp(false)
    }
  }

  const handleToggleUwpLoopback = async (
    item: OmniUwpContainer,
    nextEnable: boolean,
  ) => {
    setErrorMessage(null)
    try {
      await omniWinSetUwpLoopback(item.sid, nextEnable)
      await handleLoadUwpContainers()
      setStatusMessage(
        `${nextEnable ? '已豁免' : '已取消豁免'} UWP 应用回环限制：${item.packageFamily}`,
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleSignedRuleUpdate = async () => {
    setUpdatingRules(true)
    setErrorMessage(null)
    setStatusMessage(null)
    try {
      const res = await omniUpdateSignedRules({
        manifestUrl: ruleManifestUrl.trim(),
        geoipUrl: ruleGeoipUrl.trim(),
        geositeUrl: ruleGeositeUrl.trim(),
        publicKey: rulePubKey.trim(),
      })
      setStatusMessage(
        res.updated
          ? `Ed25519 验签规则集已热更新至 ${res.installedDir}`
          : '规则集签名校验通过且已是最新版本',
      )
    } catch (err) {
      setErrorMessage(String(err))
    } finally {
      setUpdatingRules(false)
    }
  }

  const filteredUwpContainers = uwpContainers.filter((c) => {
    const q = uwpFilter.trim().toLowerCase()
    if (!q) return true
    return (
      c.packageFamily.toLowerCase().includes(q) ||
      c.displayName.toLowerCase().includes(q) ||
      c.sid.toLowerCase().includes(q)
    )
  })

  return (
    <BasePage
      title="双核工程室"
      header={
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <Button
            size="small"
            variant="text"
            endIcon={<OpenInNewRoundedIcon fontSize="small" />}
            onClick={() => void navigate('/rules')}
          >
            分流规则表
          </Button>
          <Button
            size="small"
            variant="text"
            endIcon={<OpenInNewRoundedIcon fontSize="small" />}
            onClick={() => void navigate('/logs')}
          >
            实时内核日志
          </Button>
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
              lg: 'minmax(0, 1.05fr) minmax(0, 1fr)',
            },
            gap: 2,
            alignItems: 'start',
          }}
        >
          {/* Left Column: Xray Anti-DPI + Guarded Merge YAML / Boa JS Pipeline */}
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
                <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                  <TuneRoundedIcon color="secondary" fontSize="small" />
                  <Box>
                    <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                      Xray 抗审查协处理器 (Anti-DPI & Mux.Cool)
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      精细化 TLS ClientHello 分片、UDP FinalMask 噪声与多路并发调优
                    </Typography>
                  </Box>
                </Stack>

                <Stack
                  direction="row"
                  spacing={0.65}
                  sx={{ flexWrap: 'wrap', rowGap: 0.65 }}
                >
                  <Chip
                    size="small"
                    clickable
                    variant="outlined"
                    label="标准无分片"
                    onClick={() => applyAntiDpiPreset('off')}
                  />
                  <Chip
                    size="small"
                    clickable
                    color="secondary"
                    variant="outlined"
                    label="轻度 TLS 分片"
                    onClick={() => applyAntiDpiPreset('light_tls')}
                  />
                  <Chip
                    size="small"
                    clickable
                    color="warning"
                    variant="outlined"
                    label="深度分片 + UDP 噪声"
                    onClick={() => applyAntiDpiPreset('deep_noise')}
                  />
                  <Chip
                    size="small"
                    clickable
                    color="info"
                    variant="outlined"
                    label="Mux.Cool 多路并发"
                    onClick={() => applyAntiDpiPreset('mux')}
                  />
                </Stack>

                <Stack direction="row" spacing={1.5} sx={{ flexWrap: 'wrap' }}>
                  <FormControlLabel
                    control={
                      <Switch
                        size="small"
                        color="secondary"
                        checked={studio.enableFragment}
                        onChange={(e) =>
                          patchStudioStore({ enableFragment: e.target.checked })
                        }
                      />
                    }
                    label={<Typography variant="caption">TCP TLS 分片</Typography>}
                  />
                  <FormControlLabel
                    control={
                      <Switch
                        size="small"
                        color="warning"
                        checked={studio.enableNoise}
                        onChange={(e) =>
                          patchStudioStore({ enableNoise: e.target.checked })
                        }
                      />
                    }
                    label={
                      <Typography variant="caption">UDP FinalMask 噪声</Typography>
                    }
                  />
                  <FormControlLabel
                    control={
                      <Switch
                        size="small"
                        color="info"
                        checked={studio.enableMux}
                        onChange={(e) =>
                          patchStudioStore({ enableMux: e.target.checked })
                        }
                      />
                    }
                    label={<Typography variant="caption">Mux.Cool 复用</Typography>}
                  />
                </Stack>

                {studio.enableFragment && (
                  <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1}>
                    <TextField
                      size="small"
                      label="Packets"
                      value={studio.fragmentPackets}
                      onChange={(e) =>
                        patchStudioStore({ fragmentPackets: e.target.value })
                      }
                    />
                    <TextField
                      size="small"
                      label="Length (Bytes)"
                      value={studio.fragmentLength}
                      onChange={(e) =>
                        patchStudioStore({ fragmentLength: e.target.value })
                      }
                    />
                    <TextField
                      size="small"
                      label="Interval (ms)"
                      value={studio.fragmentDelay}
                      onChange={(e) =>
                        patchStudioStore({ fragmentDelay: e.target.value })
                      }
                    />
                  </Stack>
                )}
              </Stack>
            </Paper>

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
                <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                  <CodeRoundedIcon color="primary" fontSize="small" />
                  <Box>
                    <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                      守卫增强管线 (Guarded Merge YAML & Boa JS)
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      自动拦截篡改固定出口、偷偷放行 UDP 或替换加密 DNS 的越权脚本
                    </Typography>
                  </Box>
                </Stack>

                <TextField
                  size="small"
                  multiline
                  minRows={3}
                  maxRows={6}
                  label="Merge YAML 覆写片段"
                  placeholder="rules:\n  - DOMAIN-SUFFIX,anthropic.com,PROXY"
                  value={studio.mergeYaml}
                  onChange={(e) =>
                    patchStudioStore({ mergeYaml: e.target.value })
                  }
                  slotProps={{
                    htmlInput: { className: 'omni-mono', style: { fontSize: 12 } },
                  }}
                />
                <TextField
                  size="small"
                  multiline
                  minRows={3}
                  maxRows={6}
                  label="Boa JS 沙箱脚本 (function main(config))"
                  placeholder="function main(config) { return config; }"
                  value={studio.jsScript}
                  onChange={(e) =>
                    patchStudioStore({ jsScript: e.target.value })
                  }
                  slotProps={{
                    htmlInput: { className: 'omni-mono', style: { fontSize: 12 } },
                  }}
                />

                <Stack direction="row" spacing={1} sx={{ flexWrap: 'wrap' }}>
                  <Button
                    size="small"
                    variant="contained"
                    disableElevation
                    onClick={() => void handleCompile()}
                  >
                    编译双核预览
                  </Button>
                  <Button
                    size="small"
                    variant="outlined"
                    color="secondary"
                    onClick={() => void handlePreviewEnhance()}
                  >
                    守卫校验增强
                  </Button>
                  <Button
                    size="small"
                    variant="outlined"
                    disabled={cleanNodes.length === 0}
                    onClick={() => void handleExportBase64()}
                  >
                    导出 Base64
                  </Button>
                  {studio.compiled && (
                    <Button
                      size="small"
                      variant="text"
                      onClick={() => setShowCompiledPreview((v) => !v)}
                    >
                      {showCompiledPreview ? '收起 JSON ▴' : '展开 JSON ▾'}
                    </Button>
                  )}
                </Stack>

                <Collapse in={Boolean(studio.compiled && showCompiledPreview)}>
                  {studio.compiled && (
                    <Stack spacing={1}>
                      <Chip
                        size="small"
                        color="info"
                        variant="outlined"
                        className="omni-mono"
                        label={`编译产物引擎：${formatEngineModeLabel(studio.compiled.engineMode)}`}
                      />
                      <TextField
                        size="small"
                        multiline
                        minRows={4}
                        maxRows={10}
                        label="Mihomo Runtime Config"
                        value={studio.compiled.mihomoConfig}
                        slotProps={{
                          htmlInput: {
                            readOnly: true,
                            className: 'omni-mono',
                            style: { fontSize: 11 },
                          },
                        }}
                      />
                      {studio.compiled.xrayConfig && (
                        <TextField
                          size="small"
                          multiline
                          minRows={4}
                          maxRows={10}
                          label="Xray Co-Processor Config"
                          value={studio.compiled.xrayConfig}
                          slotProps={{
                            htmlInput: {
                              readOnly: true,
                              className: 'omni-mono',
                              style: { fontSize: 11 },
                            },
                          }}
                        />
                      )}
                    </Stack>
                  )}
                </Collapse>
              </Stack>
            </Paper>
          </Stack>

          {/* Right Column: Windows Acceleration + OMNISYNC1 + Signed Rules */}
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
                  <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                    <MemoryRoundedIcon color="info" fontSize="small" />
                    <Box>
                      <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                        Windows 原生系统加速与 UWP 回环豁免
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        持久化 IPC 守护协程 · dnsapi 秒刷 · AppContainer SID 豁免
                      </Typography>
                    </Box>
                  </Stack>
                  <Button
                    size="small"
                    variant="text"
                    onClick={() => void handleRefreshWinOpt()}
                  >
                    刷新遥测
                  </Button>
                </Stack>

                {winOptStatus && (
                  <Box
                    sx={{
                      display: 'grid',
                      gridTemplateColumns: 'repeat(3, minmax(0, 1fr))',
                      gap: 1,
                    }}
                  >
                    <Box
                      sx={{
                        p: 1.1,
                        borderRadius: 1.75,
                        border: '1px solid',
                        borderColor: 'divider',
                        bgcolor: alpha(
                          theme.palette.background.default,
                          isDark ? 0.45 : 0.6,
                        ),
                      }}
                    >
                      <Typography variant="caption" color="text.secondary">
                        持久化 IPC 延迟
                      </Typography>
                      <Typography
                        variant="body2"
                        className="omni-mono"
                        sx={{ fontWeight: 700 }}
                      >
                        {winOptStatus.ipcRoundtripUs} µs
                      </Typography>
                    </Box>
                    <Box
                      sx={{
                        p: 1.1,
                        borderRadius: 1.75,
                        border: '1px solid',
                        borderColor: 'divider',
                        bgcolor: alpha(
                          theme.palette.background.default,
                          isDark ? 0.45 : 0.6,
                        ),
                      }}
                    >
                      <Typography variant="caption" color="text.secondary">
                        TUN 协议栈模式
                      </Typography>
                      <Typography
                        variant="body2"
                        className="omni-mono"
                        sx={{ fontWeight: 700 }}
                      >
                        {winOptStatus.tunStackMode}
                      </Typography>
                    </Box>
                    <Box
                      sx={{
                        p: 1.1,
                        borderRadius: 1.75,
                        border: '1px solid',
                        borderColor: 'divider',
                        bgcolor: alpha(
                          theme.palette.background.default,
                          isDark ? 0.45 : 0.6,
                        ),
                      }}
                    >
                      <Typography variant="caption" color="text.secondary">
                        切网自愈次数
                      </Typography>
                      <Typography
                        variant="body2"
                        className="omni-mono"
                        sx={{ fontWeight: 700 }}
                      >
                        {winOptStatus.autoHealCount}
                      </Typography>
                    </Box>
                  </Box>
                )}

                {tunServiceStatus?.supported && (
                  <Box
                    sx={{
                      p: 1.35,
                      borderRadius: 2,
                      border: '1px solid',
                      borderColor: tunServiceStatus.tunReady
                        ? alpha(theme.palette.success.main, 0.5)
                        : alpha(theme.palette.warning.main, 0.5),
                      bgcolor: alpha(
                        tunServiceStatus.tunReady
                          ? theme.palette.success.main
                          : theme.palette.warning.main,
                        isDark ? 0.08 : 0.04,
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
                          rowGap: 0.5,
                        }}
                      >
                        <Box>
                          <Typography variant="caption" sx={{ fontWeight: 700 }}>
                            免管理员 TUN 后台服务 (OmniProxyService)
                          </Typography>
                          <Typography
                            variant="caption"
                            color="text.secondary"
                            className="omni-mono"
                            sx={{ display: 'block', fontSize: 10.5 }}
                          >
                            {`installed=${tunServiceStatus.installed} · running=${tunServiceStatus.running} · version=${tunServiceStatus.version ?? '-'} · corePid=${tunServiceStatus.corePid ?? '-'} · tunReady=${tunServiceStatus.tunReady}`}
                          </Typography>
                        </Box>
                        <Chip
                          size="small"
                          color={tunServiceStatus.tunReady ? 'success' : 'warning'}
                          variant="filled"
                          label={
                            tunServiceStatus.running
                              ? '免管理员服务运行中'
                              : tunServiceStatus.isAdmin
                                ? '管理员模式直通'
                                : '未安装/未运行'
                          }
                          sx={{ height: 20, fontSize: 10.5 }}
                        />
                      </Stack>
                      {tunServiceStatus.detail && (
                        <Typography variant="caption" color="text.secondary">
                          {tunServiceStatus.detail}
                        </Typography>
                      )}
                      <Stack direction="row" spacing={1} sx={{ flexWrap: 'wrap' }}>
                        <Button
                          size="small"
                          variant="contained"
                          color={tunServiceStatus.running ? 'primary' : 'warning'}
                          disableElevation
                          disabled={tunServiceBusy}
                          onClick={() => void handleInstallTunService()}
                        >
                          {tunServiceBusy ? '处理中...' : '安装 / 修复后台服务'}
                        </Button>
                        {tunServiceStatus.installed && (
                          <Button
                            size="small"
                            variant="outlined"
                            color="error"
                            disabled={tunServiceBusy}
                            onClick={() => void handleUninstallTunService()}
                          >
                            卸载后台服务
                          </Button>
                        )}
                        <Button
                          size="small"
                          variant="outlined"
                          disabled={tunServiceBusy}
                          onClick={() => void handleRefreshWinOpt()}
                        >
                          刷新状态
                        </Button>
                      </Stack>
                    </Stack>
                  </Box>
                )}

                {conflictReport?.hasConflict && (
                  <Alert
                    severity="warning"
                    action={
                      <Button
                        color="inherit"
                        size="small"
                        disabled={takingOverConflicts}
                        onClick={() => void handleTakeoverProxyConflicts()}
                      >
                        {takingOverConflicts
                          ? '接管中...'
                          : '一键关闭冲突代理并接管'}
                      </Button>
                    }
                  >
                    {conflictReport.summary ??
                      `检测到冲突代理或系统代理劫持（端口 ${conflictReport.desiredPort}）`}
                  </Alert>
                )}

                <Stack direction="row" spacing={1} sx={{ flexWrap: 'wrap' }}>
                  <Button
                    size="small"
                    variant="outlined"
                    startIcon={<DnsRoundedIcon fontSize="small" />}
                    onClick={() => void handleFlushWinDns()}
                  >
                    秒刷 Windows DNS
                  </Button>
                  <Button
                    size="small"
                    variant="outlined"
                    onClick={() =>
                      void handleToggleUrlSchemes(
                        !winOptStatus?.urlSchemesRegistered,
                      )
                    }
                  >
                    {winOptStatus?.urlSchemesRegistered
                      ? '解除浏览器唤起协议'
                      : '注册浏览器唤起协议'}
                  </Button>
                  <Button
                    size="small"
                    variant="outlined"
                    disabled={loadingUwp}
                    onClick={() => void handleLoadUwpContainers()}
                  >
                    {loadingUwp ? '扫描中...' : '扫描 UWP 容器'}
                  </Button>
                </Stack>

                {uwpContainers.length > 0 && (
                  <Stack spacing={1}>
                    <TextField
                      size="small"
                      placeholder="筛选 UWP 应用名或包名..."
                      value={uwpFilter}
                      onChange={(e) => setUwpFilter(e.target.value)}
                    />
                    <Stack
                      spacing={0.6}
                      sx={{ maxHeight: 190, overflowY: 'auto', pr: 0.5 }}
                    >
                      {filteredUwpContainers.slice(0, 30).map((item) => (
                        <Stack
                          key={item.sid}
                          direction="row"
                          sx={{
                            justifyContent: 'space-between',
                            alignItems: 'center',
                            px: 1.1,
                            py: 0.5,
                            borderRadius: 1.5,
                            border: '1px solid',
                            borderColor: 'divider',
                          }}
                        >
                          <Box sx={{ minWidth: 0, pr: 1 }}>
                            <Typography
                              variant="caption"
                              noWrap
                              sx={{ display: 'block', fontWeight: 600 }}
                            >
                              {item.displayName || item.packageFamily}
                            </Typography>
                            <Typography
                              variant="caption"
                              color="text.secondary"
                              className="omni-mono"
                              noWrap
                              sx={{ display: 'block', fontSize: 10 }}
                            >
                              {item.packageFamily}
                            </Typography>
                          </Box>
                          <Switch
                            size="small"
                            checked={item.loopbackExempt}
                            onChange={(e) =>
                              void handleToggleUwpLoopback(
                                item,
                                e.target.checked,
                              )
                            }
                          />
                        </Stack>
                      ))}
                    </Stack>
                  </Stack>
                )}
              </Stack>
            </Paper>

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
                <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                  <CloudSyncRoundedIcon color="primary" fontSize="small" />
                  <Box>
                    <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                      OMNISYNC1 端到端加密同步 & WebDAV
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      Argon2id + AES-256-GCM 零明文同步光路拓扑、节点与自签设置
                    </Typography>
                  </Box>
                </Stack>

                <TextField
                  size="small"
                  type="password"
                  label="端到端主口令 (Passphrase)"
                  value={syncPassphrase}
                  onChange={(e) => setSyncPassphrase(e.target.value)}
                />
                <TextField
                  size="small"
                  multiline
                  minRows={2}
                  maxRows={4}
                  placeholder="OMNISYNC1:... 离线加密同步文本"
                  value={syncBundleText}
                  onChange={(e) => setSyncBundleText(e.target.value)}
                  slotProps={{
                    htmlInput: { className: 'omni-mono', style: { fontSize: 11 } },
                  }}
                />
                <Stack direction="row" spacing={1}>
                  <Button
                    size="small"
                    variant="contained"
                    disableElevation
                    onClick={() => void handleSealLocal()}
                  >
                    生成加密包
                  </Button>
                  <Button
                    size="small"
                    variant="outlined"
                    onClick={() => void handleOpenLocal()}
                  >
                    解密并恢复
                  </Button>
                </Stack>

                <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1}>
                  <TextField
                    size="small"
                    label="WebDAV URL"
                    value={webdavUrl}
                    onChange={(e) => setWebdavUrl(e.target.value)}
                    sx={{ flex: 1 }}
                  />
                  <TextField
                    size="small"
                    label="用户名"
                    value={webdavUser}
                    onChange={(e) => setWebdavUser(e.target.value)}
                    sx={{ width: { xs: '100%', sm: 120 } }}
                  />
                  <TextField
                    size="small"
                    type="password"
                    label="应用密码"
                    value={webdavPass}
                    onChange={(e) => setWebdavPass(e.target.value)}
                    sx={{ width: { xs: '100%', sm: 120 } }}
                  />
                </Stack>
                <Stack direction="row" spacing={1}>
                  <Button
                    size="small"
                    variant="outlined"
                    onClick={() => void handleWebDavPush()}
                  >
                    加密推送 WebDAV
                  </Button>
                  <Button
                    size="small"
                    variant="outlined"
                    onClick={() => void handleWebDavPull()}
                  >
                    WebDAV 拉取恢复
                  </Button>
                </Stack>
              </Stack>
            </Paper>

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
                <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                  <GppGoodRoundedIcon color="success" fontSize="small" />
                  <Box>
                    <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                      Ed25519 验签规则库热更新
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      校验 manifest 数字签名与 GeoIP / GeoSite SHA-256 后原子替换
                    </Typography>
                  </Box>
                </Stack>
                <TextField
                  size="small"
                  label="签名 Manifest URL"
                  value={ruleManifestUrl}
                  onChange={(e) => setRuleManifestUrl(e.target.value)}
                />
                <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1}>
                  <TextField
                    size="small"
                    label="GeoIP URL"
                    value={ruleGeoipUrl}
                    onChange={(e) => setRuleGeoipUrl(e.target.value)}
                    sx={{ flex: 1 }}
                  />
                  <TextField
                    size="small"
                    label="GeoSite URL"
                    value={ruleGeositeUrl}
                    onChange={(e) => setRuleGeositeUrl(e.target.value)}
                    sx={{ flex: 1 }}
                  />
                </Stack>
                <TextField
                  size="small"
                  label="Ed25519 公钥 (Hex / Base64)"
                  value={rulePubKey}
                  onChange={(e) => setRulePubKey(e.target.value)}
                />
                <Box>
                  <Button
                    size="small"
                    variant="outlined"
                    disabled={updatingRules}
                    onClick={() => void handleSignedRuleUpdate()}
                  >
                    {updatingRules ? '验签更新中...' : '验签并热更新规则集'}
                  </Button>
                </Box>
              </Stack>
            </Paper>
          </Stack>
        </Box>
      </Stack>
    </BasePage>
  )
}

export default OmniCoreLabPage
