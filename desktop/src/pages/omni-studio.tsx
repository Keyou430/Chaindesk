import ArrowForwardRoundedIcon from '@mui/icons-material/ArrowForwardRounded'
import AutoFixHighRoundedIcon from '@mui/icons-material/AutoFixHighRounded'
import BoltRoundedIcon from '@mui/icons-material/BoltRounded'
import CheckCircleRoundedIcon from '@mui/icons-material/CheckCircleRounded'
import CloudSyncRoundedIcon from '@mui/icons-material/CloudSyncRounded'
import ContentPasteGoRoundedIcon from '@mui/icons-material/ContentPasteGoRounded'
import DnsRoundedIcon from '@mui/icons-material/DnsRounded'
import HubRoundedIcon from '@mui/icons-material/HubRounded'
import LockOpenRoundedIcon from '@mui/icons-material/LockOpenRounded'
import PlayArrowRoundedIcon from '@mui/icons-material/PlayArrowRounded'
import PowerSettingsNewRoundedIcon from '@mui/icons-material/PowerSettingsNewRounded'
import QrCode2RoundedIcon from '@mui/icons-material/QrCode2Rounded'
import RadarRoundedIcon from '@mui/icons-material/RadarRounded'
import SecurityRoundedIcon from '@mui/icons-material/SecurityRounded'
import SpeedRoundedIcon from '@mui/icons-material/SpeedRounded'
import TuneRoundedIcon from '@mui/icons-material/TuneRounded'
import VerifiedUserRoundedIcon from '@mui/icons-material/VerifiedUserRounded'
import {
  Alert,
  Box,
  Button,
  Checkbox,
  Chip,
  Collapse,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControlLabel,
  IconButton,
  LinearProgress,
  MenuItem,
  Paper,
  Stack,
  Switch,
  Tab,
  Tabs,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material'
import { alpha, useTheme } from '@mui/material/styles'
import { QRCodeSVG } from 'qrcode.react'
import { useEffect, useState } from 'react'

import { BasePage } from '@/components/base'
import type {
  OmniCompileResult,
  OmniNode,
  OmniNodeDelayResult,
  OmniSavedExitProfile,
  OmniSubscriptionMetadata,
  OmniSyncPayload,
  OmniSyncPayload_Serialize,
  OmniUnlockResult,
  OmniUwpContainer,
  OmniWindowsOptimizationStatus,
} from '@/services/bindings'
import {
  getProfiles,
  omniBatchPing,
  omniCompilePlan,
  omniConnectSession,
  omniCancelConnection,
  omniDecodeQrImage,
  omniDeleteSavedExit,
  omniDisconnectSession,
  omniExportNodeUri,
  omniExportSubscriptionBase64,
  omniImportRemoteUrl,
  omniImportUniversal,
  omniLoadSavedExits,
  omniPrecheckCandidateUnlock,
  omniPreviewGuardedEnhance,
  omniProbeUnlock,
  omniSaveExitProfile,
  omniSyncOpen,
  omniSyncPullWebdav,
  omniSyncPushWebdav,
  omniSyncSeal,
  omniTakePendingDeepLinks,
  omniUpdateSignedRules,
  omniWinFlushDns,
  omniWinGetOptimizationStatus,
  omniWinListUwpContainers,
  omniWinRegisterUrlSchemes,
  omniWinSetUwpLoopback,
  readProfileFile,
} from '@/services/cmds'
import { errorDetail } from '@/services/notice-service'
import { useAppReads, useOmniSession } from '@/store/app-store-context'

import ChainPage from './chain'

const WORKSPACE_STORAGE_KEY = 'omniproxy.workspaceMode'

export function extractDeepLinkTarget(rawText: string): {
  kind: 'remote' | 'raw'
  value: string
} {
  const trimmed = rawText.trim()
  if (/^https:\/\//i.test(trimmed)) {
    return { kind: 'remote', value: trimmed }
  }
  if (/^(omniproxy|clash|clash-verge|v2rayng):\/\//i.test(trimmed)) {
    try {
      const parsed = new URL(trimmed)
      const rawUrl =
        parsed.searchParams.get('url') ?? parsed.searchParams.get('config')
      if (rawUrl) {
        const decoded = rawUrl.startsWith('https://')
          ? rawUrl
          : decodeURIComponent(rawUrl)
        if (/^https:\/\//i.test(decoded)) {
          return { kind: 'remote', value: decoded }
        }
      }
    } catch {
      // fall through to raw import
    }
  }
  return { kind: 'raw', value: trimmed }
}

/**
 * Parses common static residential / SOCKS5 exit formats in one paste:
 *  1) socks5://user:pass@154.12.34.56:10800#美国原生ISP
 *  2) user:pass@154.12.34.56:10800
 *  3) 154.12.34.56:10800:user:pass
 *  4) 154.12.34.56:10800
 */
export function parseQuickExitLine(raw: string): {
  label: string
  host: string
  port: string
  username: string
  password: string
} | null {
  const trimmed = raw.trim()
  if (!trimmed) return null

  // Format 1: URL scheme (socks5://, socks5h://, http://)
  if (/^(socks5h?|https?):\/\//i.test(trimmed)) {
    try {
      const u = new URL(trimmed)
      const host = u.hostname.trim()
      const portNum = Number.parseInt(u.port || '1080', 10)
      if (!host || Number.isNaN(portNum) || portNum < 1 || portNum > 65535) {
        return null
      }
      const label = u.hash
        ? decodeURIComponent(u.hash.slice(1)).trim()
        : `${host}:${portNum}`
      return {
        label: label || `${host}:${portNum}`,
        host,
        port: String(portNum),
        username: u.username ? decodeURIComponent(u.username) : '',
        password: u.password ? decodeURIComponent(u.password) : '',
      }
    } catch {
      return null
    }
  }

  // Format 2: user:pass@host:port (fall through if '@' actually belongs to password in host:port:user:p@ss)
  if (trimmed.includes('@')) {
    try {
      const u = new URL(`socks5://${trimmed}`)
      const host = u.hostname.trim()
      const portNum = Number.parseInt(u.port || '1080', 10)
      if (host && !Number.isNaN(portNum) && portNum >= 1 && portNum <= 65535) {
        return {
          label: `${host}:${portNum}`,
          host,
          port: String(portNum),
          username: u.username ? decodeURIComponent(u.username) : '',
          password: u.password ? decodeURIComponent(u.password) : '',
        }
      }
    } catch {
      // '@' may be inside password of host:port:user:pass; fall through
    }
  }

  // Format 3 & 4: host:port:user:pass OR host:port
  const parts = trimmed.split(':')
  if (parts.length >= 2) {
    const host = parts[0].trim()
    const portNum = Number.parseInt(parts[1].trim(), 10)
    if (!host || Number.isNaN(portNum) || portNum < 1 || portNum > 65535) {
      return null
    }
    const username = parts.length >= 3 ? parts[2] : ''
    const password = parts.length >= 4 ? parts.slice(3).join(':') : ''
    return {
      label: `${host}:${portNum}`,
      host,
      port: String(portNum),
      username,
      password,
    }
  }
  return null
}

export function filterAndSortNodes(
  nodes: OmniNode[],
  query: string,
  sortByDelay: boolean,
  delayMap: Record<string, OmniNodeDelayResult>,
): OmniNode[] {
  const q = query.trim().toLowerCase()
  const filtered = q
    ? nodes.filter(
        (n) =>
          n.name.toLowerCase().includes(q) ||
          n.protocol.toLowerCase().includes(q) ||
          n.server.toLowerCase().includes(q),
      )
    : [...nodes]
  if (!sortByDelay) {
    return filtered
  }
  return filtered.sort((a, b) => {
    const da = delayMap[a.id]
    const db = delayMap[b.id]
    const va =
      da?.healthy && da.delayMs > 0 ? da.delayMs : Number.MAX_SAFE_INTEGER
    const vb =
      db?.healthy && db.delayMs > 0 ? db.delayMs : Number.MAX_SAFE_INTEGER
    return va - vb
  })
}

export function pickFastestHealthyNodeId(
  nodes: OmniNode[],
  delayMap: Record<string, OmniNodeDelayResult>,
): string | null {
  let bestId: string | null = null
  let bestMs = Number.MAX_SAFE_INTEGER
  for (const node of nodes) {
    if (node.rejection) continue
    const d = delayMap[node.id]
    if (d?.healthy && d.delayMs > 0 && d.delayMs < bestMs) {
      bestMs = d.delayMs
      bestId = node.id
    }
  }
  return bestId
}

export function toggleHopSelection(
  current: string[],
  nodeId: string,
): string[] {
  if (current.includes(nodeId)) {
    return current.filter((id) => id !== nodeId)
  }
  if (current.length >= 6) {
    return current
  }
  return [...current, nodeId]
}

export function selectNodeForTopology(
  current: string[],
  nodeId: string,
  topology: 'single' | 'chain',
): string[] {
  if (topology === 'single') {
    return current.length === 1 && current[0] === nodeId ? [] : [nodeId]
  }
  return toggleHopSelection(current, nodeId)
}

export function engineBadgeColor(
  hint?: string | null,
): 'primary' | 'secondary' | 'success' | 'default' {
  switch (hint) {
    case 'xray':
      return 'secondary'
    case 'mihomo':
      return 'primary'
    case 'both':
      return 'success'
    default:
      return 'default'
  }
}

export function latencyBadgeColor(
  delay?: OmniNodeDelayResult,
): 'success' | 'warning' | 'error' | 'default' {
  if (!delay) return 'default'
  if (!delay.healthy || delay.delayMs <= 0) return 'error'
  if (delay.delayMs < 150) return 'success'
  return 'warning'
}

export function formatSubscriptionQuota(
  meta: OmniSubscriptionMetadata | null,
): { usedGb: string; totalGb: string; percent: number } | null {
  if (!meta || meta.totalBytes <= 0) return null
  const used = Math.max(0, meta.uploadBytes + meta.downloadBytes)
  const usedGb = (used / 1073741824).toFixed(2)
  const totalGb = (meta.totalBytes / 1073741824).toFixed(2)
  const percent = Math.min(100, Math.round((used / meta.totalBytes) * 100))
  return { usedGb, totalGb, percent }
}

function formatEngineModeLabel(mode?: string | null): string {
  switch (mode) {
    case 'hybrid_xray_mihomo':
      return 'Xray + Mihomo 双核桥接'
    case 'xray_only':
      return 'Xray 抗审查直驱'
    case 'mihomo_only':
      return 'Mihomo 智能分流内核'
    default:
      return '双核自适应调度'
  }
}

function readInitialWorkspaceMode(): 'simple' | 'pro' {
  try {
    const saved = window.localStorage.getItem(WORKSPACE_STORAGE_KEY)
    if (saved === 'simple') return 'simple'
  } catch {
    // ignore storage errors
  }
  return 'pro'
}

function formatTunFallbackNotice(reason?: string | null): string {
  if (!reason) return ''
  if (reason.includes('ELEVATION_REQUIRED')) {
    return '当前以普通权限运行，已自动切换为「系统代理」完成连接（如确实需要 TUN 虚拟网卡，右键程序以管理员身份运行即可）。'
  }
  if (reason.includes('SYSTEM_PROXY_CONFLICT')) {
    return '检测到其他代理程序正在占用系统代理，已改为仅本地端口监听模式，避免冲突。'
  }
  return `TUN 虚拟网卡未能启用，已自动切换为「系统代理」继续运行（${reason}）。`
}

type StudioSection = 'nodes' | 'unlock_sync' | 'advanced'
type QuickNodeScope = 'all' | 'fast' | 'xray' | 'selected'

const STUDIO_PREFS_KEY = 'omniproxy.studioPrefs.v1'

interface StudioRuntimeSnapshot {
  activeSection: StudioSection
  rawInput: string
  remoteUrl: string
  subMeta: OmniSubscriptionMetadata | null
  delayMap: Record<string, OmniNodeDelayResult>
  detectedFormat: string | null
  nodes: OmniNode[]
  selectedHops: string[]
  topology: 'single' | 'chain'
  preset: 'allProxy' | 'chinaDirect'
  sortByDelay: boolean
  enableUdp: boolean
  enableFragment: boolean
  fragmentPackets: string
  fragmentLength: string
  fragmentDelay: string
  enableNoise: boolean
  enableMux: boolean
  enableSystemProxy: boolean
  enableTunMode: boolean
  expectedIpv4: string
  exitHost: string
  exitPort: string
  mergeYaml: string
  jsScript: string
  compiled: OmniCompileResult | null
  unlockResults: OmniUnlockResult[]
}

function loadInitialStudioSnapshot(): StudioRuntimeSnapshot {
  const base: StudioRuntimeSnapshot = {
    activeSection: 'nodes',
    rawInput: '',
    remoteUrl: '',
    subMeta: null,
    delayMap: {},
    detectedFormat: null,
    nodes: [],
    selectedHops: [],
    topology: 'single',
    preset: 'chinaDirect',
    sortByDelay: true,
    enableUdp: false,
    enableFragment: false,
    fragmentPackets: 'tlshello',
    fragmentLength: '50-100',
    fragmentDelay: '10-20',
    enableNoise: false,
    enableMux: false,
    enableSystemProxy: true,
    enableTunMode: false,
    expectedIpv4: '',
    exitHost: '',
    exitPort: '1080',
    mergeYaml: '',
    jsScript: '',
    compiled: null,
    unlockResults: [],
  }
  try {
    const raw = window.localStorage.getItem(STUDIO_PREFS_KEY)
    if (!raw) return base
    const parsed = JSON.parse(raw) as Partial<StudioRuntimeSnapshot>
    return {
      ...base,
      remoteUrl: typeof parsed.remoteUrl === 'string' ? parsed.remoteUrl : '',
      topology: parsed.topology === 'chain' ? 'chain' : 'single',
      preset: parsed.preset === 'allProxy' ? 'allProxy' : 'chinaDirect',
      sortByDelay:
        typeof parsed.sortByDelay === 'boolean' ? parsed.sortByDelay : true,
      enableUdp: Boolean(parsed.enableUdp),
      enableFragment: Boolean(parsed.enableFragment),
      fragmentPackets:
        typeof parsed.fragmentPackets === 'string'
          ? parsed.fragmentPackets
          : 'tlshello',
      fragmentLength:
        typeof parsed.fragmentLength === 'string'
          ? parsed.fragmentLength
          : '50-100',
      fragmentDelay:
        typeof parsed.fragmentDelay === 'string'
          ? parsed.fragmentDelay
          : '10-20',
      enableNoise: Boolean(parsed.enableNoise),
      enableMux: Boolean(parsed.enableMux),
      enableSystemProxy:
        typeof parsed.enableSystemProxy === 'boolean'
          ? parsed.enableSystemProxy
          : true,
      enableTunMode: Boolean(parsed.enableTunMode),
    }
  } catch {
    return base
  }
}

let cachedStudioSnapshot: StudioRuntimeSnapshot | null = null
function getStudioSnapshot(): StudioRuntimeSnapshot {
  if (!cachedStudioSnapshot) {
    cachedStudioSnapshot = loadInitialStudioSnapshot()
  }
  return cachedStudioSnapshot
}

const OmniStudioPage = () => {
  const theme = useTheme()
  const initSnap = getStudioSnapshot()
  const [workspaceMode, setWorkspaceModeState] = useState<'simple' | 'pro'>(
    readInitialWorkspaceMode,
  )
  const [activeSection, setActiveSection] = useState<StudioSection>(
    initSnap.activeSection,
  )
  const [showRawPaste, setShowRawPaste] = useState(false)
  const [showConnectOptions, setShowConnectOptions] = useState(false)
  const [showManualExitForm, setShowManualExitForm] = useState(false)
  const [nodeScope, setNodeScope] = useState<QuickNodeScope>('all')
  const [showCompiledPreview, setShowCompiledPreview] = useState(false)

  const setWorkspaceMode = (next: 'simple' | 'pro') => {
    setWorkspaceModeState(next)
    try {
      window.localStorage.setItem(WORKSPACE_STORAGE_KEY, next)
    } catch {
      // ignore storage errors
    }
  }

  const [rawInput, setRawInput] = useState(initSnap.rawInput)
  const [remoteUrl, setRemoteUrl] = useState(initSnap.remoteUrl)
  const [subMeta, setSubMeta] = useState<OmniSubscriptionMetadata | null>(
    initSnap.subMeta,
  )
  const [delayMap, setDelayMap] = useState<Record<string, OmniNodeDelayResult>>(
    initSnap.delayMap,
  )
  const [pingingNodes, setPingingNodes] = useState(false)
  const [detectedFormat, setDetectedFormat] = useState<string | null>(
    initSnap.detectedFormat,
  )
  const [nodes, setNodes] = useState<OmniNode[]>(initSnap.nodes)
  const [nodeFilter, setNodeFilter] = useState('')
  const [sortByDelay, setSortByDelay] = useState(initSnap.sortByDelay)
  const [selectedHops, setSelectedHops] = useState<string[]>(
    initSnap.selectedHops,
  )
  const [topology, setTopology] = useState<'single' | 'chain'>(
    initSnap.topology,
  )
  const [preset, setPreset] = useState<'allProxy' | 'chinaDirect'>(
    initSnap.preset,
  )
  const [enableUdp, setEnableUdp] = useState(initSnap.enableUdp)
  const [mergeYaml, setMergeYaml] = useState(initSnap.mergeYaml)
  const [jsScript, setJsScript] = useState(initSnap.jsScript)
  const [exitHost, setExitHost] = useState(initSnap.exitHost)
  const [exitPort, setExitPort] = useState(initSnap.exitPort)
  const [exitUsername, setExitUsername] = useState('')
  const [exitPassword, setExitPassword] = useState('')
  const [exitLabel, setExitLabel] = useState('')
  const [activeSavedExitId, setActiveSavedExitId] = useState<string | null>(
    null,
  )
  const [savedExits, setSavedExits] = useState<OmniSavedExitProfile[]>([])
  const [quickExitPaste, setQuickExitPaste] = useState('')
  const [chainGuideMode, setChainGuideMode] = useState<
    'static_exit' | 'multi_node'
  >('static_exit')

  // Xray Anti-DPI controls (ported from v2rayNG)
  const [enableFragment, setEnableFragment] = useState(initSnap.enableFragment)
  const [fragmentPackets, setFragmentPackets] = useState(
    initSnap.fragmentPackets,
  )
  const [fragmentLength, setFragmentLength] = useState(initSnap.fragmentLength)
  const [fragmentDelay, setFragmentDelay] = useState(initSnap.fragmentDelay)
  const [enableNoise, setEnableNoise] = useState(initSnap.enableNoise)
  const [enableMux, setEnableMux] = useState(initSnap.enableMux)

  // Execution plan, session state & QR export
  const [compiled, setCompiled] = useState<OmniCompileResult | null>(
    initSnap.compiled,
  )
  const sessionReads = useAppReads()
  const sessionStatus = useOmniSession() ?? {
    phase: 'disconnected',
    revision: 0,
  }
  const setSessionStatus = sessionReads.acceptOmniSession
  const [expectedIpv4, setExpectedIpv4] = useState(initSnap.expectedIpv4)
  const [enableSystemProxy, setEnableSystemProxy] = useState(
    initSnap.enableSystemProxy,
  )
  const [enableTunMode, setEnableTunMode] = useState(initSnap.enableTunMode)
  const [connectingSession, setConnectingSession] = useState(false)
  const [disconnectingSession, setDisconnectingSession] = useState(false)
  const [qrUri, setQrUri] = useState<string | null>(null)
  const [statusMessage, setStatusMessage] = useState<string | null>(null)
  const [errorMessage, setErrorMessage] = useState<string | null>(null)
  const [winOptStatus, setWinOptStatus] =
    useState<OmniWindowsOptimizationStatus | null>(null)
  const [uwpContainers, setUwpContainers] = useState<OmniUwpContainer[]>([])
  const [uwpFilter, setUwpFilter] = useState('')
  const [loadingUwp, setLoadingUwp] = useState(false)
  const [ruleManifestUrl, setRuleManifestUrl] = useState('')
  const [ruleGeoipUrl, setRuleGeoipUrl] = useState('')
  const [ruleGeositeUrl, setRuleGeositeUrl] = useState('')
  const [rulePubKey, setRulePubKey] = useState('')
  const [updatingRules, setUpdatingRules] = useState(false)

  useEffect(() => {
    const consumeDeepLinks = async () => {
      const pending = await omniTakePendingDeepLinks().catch(() => [])
      if (pending.length === 0) return
      setWorkspaceMode('pro')
      setActiveSection('nodes')
      const latest = pending[pending.length - 1]
      const target = extractDeepLinkTarget(latest)
      if (target.kind === 'remote') {
        setRemoteUrl(target.value)
        const res = await omniImportRemoteUrl(target.value, true)
        setNodes(res.nodes)
        setSubMeta(res.metadata)
        setDetectedFormat(res.format ?? 'clash-yaml')
        const firstValid = res.nodes.find((n) => !n.rejection)
        setSelectedHops(firstValid ? [firstValid.id] : [])
        setStatusMessage(`已响应外部协议唤起并拉取 ${res.nodes.length} 个节点`)
      } else {
        setRawInput(target.value)
        const res = await omniImportUniversal(target.value)
        setNodes(res.nodes)
        setDetectedFormat(res.format ?? 'uri-list')
        const firstValid = res.nodes.find((n) => !n.rejection)
        setSelectedHops(firstValid ? [firstValid.id] : [])
        setStatusMessage(`已响应外部协议唤起并解析 ${res.nodes.length} 个节点`)
      }
    }

    void consumeDeepLinks()
    const onFocus = () => void consumeDeepLinks()
    window.addEventListener('focus', onFocus)
    if (workspaceMode === 'pro') {
      void omniWinGetOptimizationStatus()
        .then(setWinOptStatus)
        .catch(() => {})
      void omniLoadSavedExits()
        .then((vault) => {
          setSavedExits(vault.items)
          const chosen =
            vault.items.find((it) => it.id === vault.activeId) ?? vault.items[0]
          if (chosen) {
            setActiveSavedExitId(chosen.id)
            setExitHost((prev) => (prev.trim() ? prev : chosen.host))
            setExitPort((prev) =>
              prev.trim() && prev !== '1080' ? prev : String(chosen.port),
            )
            setExitUsername((prev) => (prev ? prev : chosen.username))
            setExitPassword((prev) => (prev ? prev : chosen.password))
            setExitLabel((prev) => (prev ? prev : chosen.label))
            if (chosen.expectedIpv4) {
              setExpectedIpv4((prev) =>
                prev.trim() ? prev : (chosen.expectedIpv4 ?? ''),
              )
            }
          }
        })
        .catch(() => {})
      if (nodes.length === 0) {
        void (async () => {
          try {
            const profs = await getProfiles()
            if (!profs.current) return
            const yamlText = await readProfileFile(profs.current)
            if (!yamlText.trim()) return
            const parsed = await omniImportUniversal(yamlText)
            if (parsed.nodes.length === 0) return
            setNodes((prev) => (prev.length === 0 ? parsed.nodes : prev))
            setDetectedFormat(parsed.format ?? 'clash-yaml')
            const firstValid = parsed.nodes.find((n) => !n.rejection)
            if (firstValid) {
              setSelectedHops((prev) =>
                prev.length === 0 ? [firstValid.id] : prev,
              )
            }
          } catch {
            // ignore silent sync when no profile file exists yet
          }
        })()
      }
    }
    return () => window.removeEventListener('focus', onFocus)
  }, [workspaceMode, nodes.length])

  // Unlock prober
  const [probeSocksAddr, setProbeSocksAddr] = useState('127.0.0.1:7897')
  const [unlockResults, setUnlockResults] = useState<OmniUnlockResult[]>(
    initSnap.unlockResults,
  )
  const [probingUnlock, setProbingUnlock] = useState(false)

  useEffect(() => {
    cachedStudioSnapshot = {
      activeSection,
      rawInput,
      remoteUrl,
      subMeta,
      delayMap,
      detectedFormat,
      nodes,
      selectedHops,
      topology,
      preset,
      sortByDelay,
      enableUdp,
      enableFragment,
      fragmentPackets,
      fragmentLength,
      fragmentDelay,
      enableNoise,
      enableMux,
      enableSystemProxy,
      enableTunMode,
      expectedIpv4,
      exitHost,
      exitPort,
      mergeYaml,
      jsScript,
      compiled,
      unlockResults,
    }
    try {
      window.localStorage.setItem(
        STUDIO_PREFS_KEY,
        JSON.stringify({
          remoteUrl,
          topology,
          preset,
          sortByDelay,
          enableUdp,
          enableFragment,
          fragmentPackets,
          fragmentLength,
          fragmentDelay,
          enableNoise,
          enableMux,
          enableSystemProxy,
          enableTunMode,
        }),
      )
    } catch {
      // ignore storage quota errors
    }
  }, [
    activeSection,
    rawInput,
    remoteUrl,
    subMeta,
    delayMap,
    detectedFormat,
    nodes,
    selectedHops,
    topology,
    preset,
    sortByDelay,
    enableUdp,
    enableFragment,
    fragmentPackets,
    fragmentLength,
    fragmentDelay,
    enableNoise,
    enableMux,
    enableSystemProxy,
    enableTunMode,
    expectedIpv4,
    exitHost,
    exitPort,
    mergeYaml,
    jsScript,
    compiled,
    unlockResults,
  ])

  // Argon2id + AES-256-GCM Encrypted Sync
  const [syncPassphrase, setSyncPassphrase] = useState('')
  const [syncBundleText, setSyncBundleText] = useState('')
  const [webdavUrl, setWebdavUrl] = useState('')
  const [webdavUser, setWebdavUser] = useState('')
  const [webdavPass, setWebdavPass] = useState('')

  if (workspaceMode === 'simple') {
    return (
      <Box sx={{ height: '100%', display: 'flex', flexDirection: 'column' }}>
        <Paper
          elevation={0}
          sx={{
            px: 2.5,
            py: 1.25,
            borderBottom: '1px solid',
            borderColor: 'divider',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
          }}
        >
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
            <SecurityRoundedIcon color="primary" fontSize="small" />
            <Typography variant="subtitle2" sx={{ fontWeight: 600 }}>
              严格两跳专列模式（固定 SOCKS5 出口强校验）
            </Typography>
          </Stack>
          <Button
            size="small"
            variant="contained"
            disableElevation
            startIcon={<HubRoundedIcon />}
            onClick={() => setWorkspaceMode('pro')}
            sx={{ borderRadius: 2, textTransform: 'none' }}
          >
            切换至全能双核控制台 (Mihomo + Xray)
          </Button>
        </Paper>
        <Box sx={{ flex: 1, overflow: 'auto' }}>
          <ChainPage />
        </Box>
      </Box>
    )
  }

  const eligibleNodes = nodes.filter((n) => !n.rejection)
  const baseDisplayedNodes = filterAndSortNodes(
    nodes,
    nodeFilter,
    sortByDelay,
    delayMap,
  )
  const displayedNodes = baseDisplayedNodes.filter((n) => {
    if (nodeScope === 'selected') return selectedHops.includes(n.id)
    if (nodeScope === 'xray') {
      return n.engineHint === 'xray' || n.protocol.toLowerCase() === 'vless'
    }
    if (nodeScope === 'fast') {
      const d = delayMap[n.id]
      return Boolean(d?.healthy && d.delayMs > 0 && d.delayMs < 180)
    }
    return true
  })

  const selectedHopNodes = selectedHops
    .map((id) => eligibleNodes.find((n) => n.id === id))
    .filter((n): n is OmniNode => Boolean(n))

  const isConnected = sessionStatus.phase === 'connected'
  const isBusySession =
    connectingSession ||
    disconnectingSession ||
    sessionStatus.phase === 'connecting' ||
    sessionStatus.phase === 'probing'
  const quotaInfo = formatSubscriptionQuota(subMeta)

  const handleTopologySwitch = (nextTopology: 'single' | 'chain') => {
    setTopology(nextTopology)
    if (nextTopology === 'single' && selectedHops.length > 1) {
      setSelectedHops([selectedHops[0]])
    }
  }

  const handleClipboardImport = async () => {
    setErrorMessage(null)
    setStatusMessage(null)
    try {
      const clip = await navigator.clipboard.readText()
      if (!clip.trim()) {
        setErrorMessage('剪贴板为空，请先复制订阅链接、URI 分享链或 YAML 内容')
        return
      }
      const target = extractDeepLinkTarget(clip)
      if (target.kind === 'remote') {
        setRemoteUrl(target.value)
        const res = await omniImportRemoteUrl(target.value, true)
        setNodes(res.nodes)
        setSubMeta(res.metadata)
        setDetectedFormat(res.format ?? 'clash-yaml')
        const firstValid = res.nodes.find((n) => !n.rejection)
        setSelectedHops(firstValid ? [firstValid.id] : [])
        setStatusMessage(
          `已从剪贴板识别远程订阅并导入 ${res.nodes.length} 个节点`,
        )
      } else {
        setRawInput(target.value)
        const res = await omniImportUniversal(target.value)
        setNodes(res.nodes)
        setSubMeta(null)
        setDetectedFormat(res.format ?? 'uri-list')
        const firstValid = res.nodes.find((n) => !n.rejection)
        setSelectedHops(firstValid ? [firstValid.id] : [])
        setStatusMessage(`已从剪贴板导入 ${res.nodes.length} 个节点`)
      }
      setActiveSection('nodes')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handlePickFastestNode = () => {
    const best = pickFastestHealthyNodeId(nodes, delayMap)
    if (!best) {
      setErrorMessage('请先执行“一键测速”以获取有效节点延迟')
      return
    }
    setSelectedHops([best])
    const found = nodes.find((n) => n.id === best)
    setStatusMessage(
      `已自动选中最低延迟节点：${found?.name ?? best} (${delayMap[best]?.delayMs} ms)`,
    )
  }

  const handlePickFastestAuto = async () => {
    setErrorMessage(null)
    if (nodes.length === 0) {
      setErrorMessage('请先导入订阅或节点')
      return
    }
    const existingBest = pickFastestHealthyNodeId(nodes, delayMap)
    if (existingBest) {
      handlePickFastestNode()
      return
    }
    if (eligibleNodes.length === 0) {
      setErrorMessage('当前没有可用节点')
      return
    }
    setPingingNodes(true)
    try {
      const results = await omniBatchPing(eligibleNodes)
      const next: Record<string, OmniNodeDelayResult> = {}
      for (const item of results) {
        next[item.nodeId] = item
      }
      setDelayMap(next)
      const best = pickFastestHealthyNodeId(nodes, next)
      if (best) {
        setSelectedHops([best])
        const found = nodes.find((n) => n.id === best)
        setStatusMessage(
          `已完成测速并选中最快节点：${found?.name ?? best} (${next[best]?.delayMs} ms)`,
        )
      } else {
        setErrorMessage(
          '测速完成，但暂未发现可用低延迟节点，请检查网络或切换其他节点',
        )
      }
    } catch (err) {
      setErrorMessage(String(err))
    } finally {
      setPingingNodes(false)
    }
  }

  const handleSmartInputImport = async () => {
    setErrorMessage(null)
    setStatusMessage(null)
    const trimmed = remoteUrl.trim()
    if (!trimmed) {
      setErrorMessage('请先粘贴机场订阅链接（https://...）或节点分享链')
      return
    }
    const target = extractDeepLinkTarget(trimmed)
    if (target.kind === 'remote') {
      try {
        const res = await omniImportRemoteUrl(target.value, true)
        setNodes(res.nodes)
        setSubMeta(res.metadata)
        setDetectedFormat(res.format ?? 'clash-yaml')
        const firstValid = res.nodes.find((n) => !n.rejection)
        setSelectedHops(firstValid ? [firstValid.id] : [])
        setStatusMessage(
          `订阅导入成功：共 ${res.nodes.length} 个节点（可点击右上角「一键连接」）`,
        )
      } catch (err) {
        setErrorMessage(String(err))
      }
      return
    }
    try {
      setRawInput(target.value)
      const res = await omniImportUniversal(target.value)
      setNodes(res.nodes)
      setSubMeta(null)
      setDetectedFormat(res.format ?? 'uri-list')
      const firstValid = res.nodes.find((n) => !n.rejection)
      setSelectedHops(firstValid ? [firstValid.id] : [])
      setStatusMessage(
        `已识别并导入 ${res.nodes.length} 个节点（格式: ${res.format ?? 'uri-list'}）`,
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
          ? '已在当前用户注册表启用 omniproxy:// · clash:// · v2rayng:// 浏览器一键唤起'
          : '已解除当前用户 URL Scheme 协议关联',
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const applyAntiDpiPreset = (
    presetKind: 'off' | 'light_tls' | 'deep_noise' | 'mux',
  ) => {
    if (presetKind === 'off') {
      setEnableFragment(false)
      setEnableNoise(false)
      setEnableMux(false)
      setStatusMessage('已切换为标准无分片传输预设')
    } else if (presetKind === 'light_tls') {
      setEnableFragment(true)
      setFragmentPackets('tlshello')
      setFragmentLength('40-90')
      setFragmentDelay('10-20')
      setEnableNoise(false)
      setStatusMessage('已应用预设：轻度 TLS ClientHello 分片抗阻断')
    } else if (presetKind === 'deep_noise') {
      setEnableFragment(true)
      setFragmentPackets('1-3')
      setFragmentLength('30-70')
      setFragmentDelay('15-30')
      setEnableNoise(true)
      setStatusMessage('已应用预设：深度抗审查 (TCP 分片 + UDP FinalMask 噪声)')
    } else {
      setEnableMux(true)
      setStatusMessage('已启用 Xray Mux.Cool 多路复用并发加速')
    }
  }

  const buildCurrentSyncPayload = (): OmniSyncPayload => ({
    schemaVersion: 1,
    exportedAt: new Date().toISOString(),
    mode: topology,
    preset,
    selectedHops,
    nodes: eligibleNodes,
    exitHost,
    exitPort: Number.parseInt(exitPort, 10) || 1080,
    exitUsername,
    exitPassword,
    expectedIpv4: '',
    antiDpi: {
      enableFragment,
      fragmentPackets,
      fragmentLength,
      fragmentDelay,
      enableNoise,
      enableMux,
    },
    perAppMode: 'off',
    perAppPackages: [],
    enableUdp,
  })

  const applySyncedPayload = (payload: OmniSyncPayload_Serialize) => {
    setTopology(payload.mode === 'chain' ? 'chain' : 'single')
    setPreset(payload.preset === 'chinaDirect' ? 'chinaDirect' : 'allProxy')
    setNodes(payload.nodes)
    setSelectedHops(payload.selectedHops)
    setExitHost(payload.exitHost)
    setExitPort(String(payload.exitPort || 1080))
    setExitUsername(payload.exitUsername)
    setExitPassword(payload.exitPassword)
    if (payload.antiDpi) {
      setEnableFragment(payload.antiDpi.enableFragment)
      setEnableNoise(payload.antiDpi.enableNoise)
      setEnableMux(payload.antiDpi.enableMux)
      if (payload.antiDpi.fragmentPackets) {
        setFragmentPackets(payload.antiDpi.fragmentPackets)
      }
      if (payload.antiDpi.fragmentLength) {
        setFragmentLength(payload.antiDpi.fragmentLength)
      }
      if (payload.antiDpi.fragmentDelay) {
        setFragmentDelay(payload.antiDpi.fragmentDelay)
      }
    }
  }

  const handleImport = async () => {
    setErrorMessage(null)
    setStatusMessage(null)
    try {
      const res = await omniImportUniversal(rawInput)
      setNodes(res.nodes)
      setSubMeta(null)
      setDetectedFormat(res.format ?? 'clash-yaml')
      const firstValid = res.nodes.find((n) => !n.rejection)
      setSelectedHops(firstValid ? [firstValid.id] : [])
      setShowRawPaste(false)
      setStatusMessage(
        `成功解析 ${res.nodes.length} 个节点（格式: ${res.format ?? 'clash-yaml'}，去重: ${res.duplicates}）`,
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleRemoteImport = async () => {
    setErrorMessage(null)
    setStatusMessage(null)
    if (!remoteUrl.trim()) {
      setErrorMessage('请先输入 HTTPS 远程订阅链接')
      return
    }
    try {
      const res = await omniImportRemoteUrl(remoteUrl.trim(), true)
      setNodes(res.nodes)
      setSubMeta(res.metadata)
      setDetectedFormat(res.format ?? 'clash-yaml')
      const firstValid = res.nodes.find((n) => !n.rejection)
      setSelectedHops(firstValid ? [firstValid.id] : [])
      setStatusMessage(
        `远程订阅拉取成功：${res.nodes.length} 个节点（静态扁平化 Provider: ${res.flattenedProviders}）`,
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleQrFileSelected = async (file?: File | null) => {
    if (!file) return
    setErrorMessage(null)
    try {
      const buf = await file.arrayBuffer()
      const bytes = new Uint8Array(buf)
      let binary = ''
      for (let i = 0; i < bytes.length; i++) {
        binary += String.fromCharCode(bytes[i])
      }
      const b64 = window.btoa(binary)
      const decoded = await omniDecodeQrImage(b64)
      setRawInput(decoded)
      const res = await omniImportUniversal(decoded)
      setNodes(res.nodes)
      setDetectedFormat(res.format ?? 'uri-list')
      const firstValid = res.nodes.find((n) => !n.rejection)
      setSelectedHops(firstValid ? [firstValid.id] : [])
      setStatusMessage(
        `成功从离线二维码图片识别导入 ${res.nodes.length} 个节点`,
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleBatchPing = async () => {
    if (eligibleNodes.length === 0) return
    setPingingNodes(true)
    setErrorMessage(null)
    try {
      const results = await omniBatchPing(eligibleNodes)
      const next: Record<string, OmniNodeDelayResult> = {}
      for (const item of results) {
        next[item.nodeId] = item
      }
      setDelayMap(next)
      setStatusMessage(`已完成 ${results.length} 个节点的无入站真连接测速`)
    } catch (err) {
      setErrorMessage(String(err))
    } finally {
      setPingingNodes(false)
    }
  }

  const handlePreviewEnhance = async () => {
    if (!compiled?.mihomoConfig) {
      setErrorMessage(
        '请先点击顶部或本页的“编译预览”生成基础配置后再运行安全增强校验',
      )
      return
    }
    setErrorMessage(null)
    try {
      const enhanced = await omniPreviewGuardedEnhance(
        compiled.mihomoConfig,
        mergeYaml || null,
        jsScript || null,
        {
          requireFixedExit: topology === 'chain' && Boolean(exitHost.trim()),
          allowUdp: enableUdp,
          allowSplitDirect: preset === 'chinaDirect',
        },
      )
      setCompiled({ ...compiled, mihomoConfig: enhanced.enhancedJson })
      setShowCompiledPreview(true)
      setStatusMessage('Merge YAML / Boa JS 增强已通过拓扑防篡改守卫校验')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleCompile = async () => {
    setErrorMessage(null)
    setStatusMessage(null)
    if (selectedHopNodes.length === 0) {
      setErrorMessage('请至少选择一个有效节点')
      setActiveSection('nodes')
      return
    }
    try {
      const result = await omniCompilePlan({
        topology,
        hops: selectedHopNodes,
        exit:
          topology === 'chain' && exitHost.trim()
            ? {
                host: exitHost.trim(),
                port: Number.parseInt(exitPort, 10) || 1080,
                username: exitUsername,
                password: exitPassword,
              }
            : undefined,
        preset,
        enableUdp,
        antiDpi: {
          enableFragment,
          fragmentPackets,
          fragmentLength,
          fragmentDelay,
          enableNoise,
          enableMux,
        },
      })
      setCompiled(result)
      setShowCompiledPreview(true)
      setActiveSection('advanced')
      setStatusMessage(
        `已生成双核执行计划：${formatEngineModeLabel(result.engineMode)}`,
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleSaveCurrentExit = async (silent = false) => {
    if (!exitHost.trim()) {
      if (!silent) {
        setErrorMessage('请先填写静态落地出口的服务器 IP 或域名后再保存')
      }
      return
    }
    try {
      const portNum = Number.parseInt(exitPort, 10) || 1080
      const vault = await omniSaveExitProfile(
        {
          id: activeSavedExitId ?? '',
          label: exitLabel.trim() || `${exitHost.trim()}:${portNum}`,
          host: exitHost.trim(),
          port: portNum,
          username: exitUsername,
          password: exitPassword,
          expectedIpv4: expectedIpv4.trim(),
        },
        true,
      )
      setSavedExits(vault.items)
      setActiveSavedExitId(vault.activeId ?? null)
      if (!silent) {
        setStatusMessage(
          `落地出口已通过系统级 DPAPI 硬件加密长效保存（共收藏 ${vault.items.length} 条落地出口，重启永久保留）`,
        )
      }
    } catch (err) {
      if (!silent) setErrorMessage(String(err))
    }
  }

  const handleSelectSavedExit = (item: OmniSavedExitProfile) => {
    setActiveSavedExitId(item.id)
    setExitLabel(item.label)
    setExitHost(item.host)
    setExitPort(String(item.port))
    setExitUsername(item.username)
    setExitPassword(item.password)
    if (item.expectedIpv4 !== undefined) {
      setExpectedIpv4(item.expectedIpv4)
    }
    setChainGuideMode('static_exit')
    void omniSaveExitProfile(item, true).catch(() => {})
    setStatusMessage(
      `已切换落地出口：${item.label} (${item.host}:${item.port})`,
    )
  }

  const handleDeleteSavedExitItem = async (id: string) => {
    try {
      const vault = await omniDeleteSavedExit(id)
      setSavedExits(vault.items)
      setActiveSavedExitId(vault.activeId ?? null)
      setStatusMessage('已从加密保险箱移除该落地出口')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleSmartParseExit = () => {
    const parsed = parseQuickExitLine(quickExitPaste)
    if (!parsed) {
      setErrorMessage(
        '未能识别格式，支持粘贴 ip:端口:用户名:密码、user:pass@ip:port 或 socks5://user:pass@ip:port#备注',
      )
      return
    }
    setActiveSavedExitId(null)
    setExitLabel(parsed.label)
    setExitHost(parsed.host)
    setExitPort(parsed.port)
    setExitUsername(parsed.username)
    setExitPassword(parsed.password)
    setQuickExitPaste('')
    void omniSaveExitProfile(
      {
        id: '',
        label: parsed.label,
        host: parsed.host,
        port: Number.parseInt(parsed.port, 10) || 1080,
        username: parsed.username,
        password: parsed.password,
        expectedIpv4: expectedIpv4.trim(),
      },
      true,
    )
      .then((vault) => {
        setSavedExits(vault.items)
        setActiveSavedExitId(vault.activeId ?? null)
        setStatusMessage(
          `已智能识别并长效加密保存落地出口：${parsed.host}:${parsed.port}`,
        )
      })
      .catch((err) => setErrorMessage(String(err)))
  }

  const handleConnectSession = async () => {
    setErrorMessage(null)
    setStatusMessage(null)
    if (selectedHopNodes.length === 0) {
      setErrorMessage('请先在“节点与订阅”面板中选择至少一个有效节点')
      setActiveSection('nodes')
      return
    }
    if (topology === 'chain' && exitHost.trim()) {
      void handleSaveCurrentExit(true)
    }
    setConnectingSession(true)
    try {
      const next = await omniConnectSession({
        compile: {
          topology,
          hops: selectedHopNodes,
          exit:
            topology === 'chain' && exitHost.trim()
              ? {
                  host: exitHost.trim(),
                  port: Number.parseInt(exitPort, 10) || 1080,
                  username: exitUsername,
                  password: exitPassword,
                }
              : undefined,
          preset,
          enableUdp,
          antiDpi: {
            enableFragment,
            fragmentPackets,
            fragmentLength,
            fragmentDelay,
            enableNoise,
            enableMux,
          },
        },
        expectedIpv4: expectedIpv4.trim() || null,
        enableSystemProxy,
        enableTunMode,
        skipOnlineProbe: false,
        mergeYaml: mergeYaml.trim() || null,
        jsScript: jsScript.trim() || null,
      })
      setSessionStatus(next)
      if (next.mixedPort) {
        setProbeSocksAddr(`127.0.0.1:${next.mixedPort}`)
      }
      setStatusMessage(
        `双核会话已连接（${formatEngineModeLabel(next.engineMode)}${next.observedIpv4 ? ` · 出口 IPv4: ${next.observedIpv4}` : ''}）`,
      )
    } catch (err) {
      const snap = await sessionReads.readOmniSession().catch(() => null)
      if (snap) setSessionStatus(snap)
      if (snap?.errorCode === 'OMNI_CONNECTION_CANCELLED') {
        setStatusMessage(
          snap.phase === 'connected'
            ? '已取消本次切换，保留之前已验证的连接'
            : '已取消连接',
        )
      } else {
        setErrorMessage(errorDetail(err))
      }
    } finally {
      setConnectingSession(false)
    }
  }

  const handleDisconnectSession = async () => {
    setErrorMessage(null)
    setDisconnectingSession(true)
    try {
      const snap = await omniDisconnectSession()
      setSessionStatus(snap)
      setStatusMessage('已安全停止双核会话并恢复系统代理')
    } catch (err) {
      setErrorMessage(errorDetail(err))
      const snap = await sessionReads.readOmniSession().catch(() => null)
      if (snap) setSessionStatus(snap)
    } finally {
      setDisconnectingSession(false)
    }
  }

  const handleCancelConnection = async () => {
    try {
      await omniCancelConnection()
      setStatusMessage('正在取消本次连接，恢复之前的连接状态…')
    } catch (err) {
      setErrorMessage(errorDetail(err))
    }
  }

  const handleShareQr = async (node: OmniNode) => {
    try {
      const uri = await omniExportNodeUri(node)
      setQrUri(uri)
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleExportBase64 = async () => {
    try {
      const b64 = await omniExportSubscriptionBase64(eligibleNodes)
      await navigator.clipboard.writeText(b64)
      setStatusMessage('已将 Base64 通用订阅导出至剪贴板')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleProbeUnlock = async () => {
    setProbingUnlock(true)
    setErrorMessage(null)
    try {
      const res = await omniProbeUnlock(probeSocksAddr.trim())
      setUnlockResults(res)
    } catch (err) {
      setErrorMessage(String(err))
    } finally {
      setProbingUnlock(false)
    }
  }

  const handlePrecheckCandidateSandbox = async () => {
    if (selectedHopNodes.length === 0) {
      setErrorMessage('请先选择候选节点后再执行连接前隔离沙箱预检')
      setActiveSection('nodes')
      return
    }
    setProbingUnlock(true)
    setErrorMessage(null)
    try {
      const res = await omniPrecheckCandidateUnlock({
        topology,
        hops: selectedHopNodes,
        exit:
          topology === 'chain' && exitHost.trim()
            ? {
                host: exitHost.trim(),
                port: Number.parseInt(exitPort, 10) || 1080,
                username: exitUsername,
                password: exitPassword,
              }
            : undefined,
        preset,
        enableUdp,
        antiDpi: {
          enableFragment,
          fragmentPackets,
          fragmentLength,
          fragmentDelay,
          enableNoise,
          enableMux,
        },
      })
      setUnlockResults(res.unlockResults)
      setStatusMessage(
        `隔离沙箱预检完成（零系统代理污染）：${formatEngineModeLabel(res.engineMode)}${res.observedIpv4 ? ` · 出口 IPv4: ${res.observedIpv4}` : ''} · 耗时 ${res.elapsedMs}ms`,
      )
    } catch (err) {
      setErrorMessage(String(err))
    } finally {
      setProbingUnlock(false)
    }
  }

  const handleSealLocal = async () => {
    setErrorMessage(null)
    try {
      const bundle = await omniSyncSeal(
        buildCurrentSyncPayload(),
        syncPassphrase,
      )
      setSyncBundleText(bundle)
      setStatusMessage('已生成 Argon2id + AES-256-GCM 加密同步包')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleOpenLocal = async () => {
    setErrorMessage(null)
    try {
      const opened = await omniSyncOpen(syncBundleText, syncPassphrase)
      applySyncedPayload(opened)
      setStatusMessage('已成功解密并恢复跨端配置')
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
      setStatusMessage('已端到端加密上传至 WebDAV（桌面与安卓互通）')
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
      setStatusMessage('已从 WebDAV 拉取并解密跨端配置')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleRefreshWinOpt = async () => {
    setErrorMessage(null)
    try {
      const snap = await omniWinGetOptimizationStatus()
      setWinOptStatus(snap)
      setStatusMessage(
        `Windows 加速引擎就绪：持久化管道 PID ${snap.persistentWorkerPid ?? '-'} · 往返延迟 ${snap.ipcRoundtripUs} µs`,
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleFlushWinDns = async () => {
    setErrorMessage(null)
    try {
      const ok = await omniWinFlushDns()
      setStatusMessage(
        ok
          ? '已通过原生 dnsapi.dll (DnsFlushResolverCache) 秒级清空 Windows DNS 缓存'
          : '当前平台无需执行 Windows DNS 刷新',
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
          ? `Ed25519 验签规则集已原子更新至 ${res.installedDir} (${res.trustedComment})`
          : `规则集签名校验通过且已是最新版本 (${res.trustedComment})`,
      )
    } catch (err) {
      setErrorMessage(String(err))
    } finally {
      setUpdatingRules(false)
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

  const filteredUwpContainers = uwpContainers.filter((c) => {
    const q = uwpFilter.trim().toLowerCase()
    if (!q) return true
    return (
      c.packageFamily.toLowerCase().includes(q) ||
      c.displayName.toLowerCase().includes(q) ||
      c.sid.toLowerCase().includes(q)
    )
  })

  const heroAccent = isConnected
    ? theme.palette.success.main
    : isBusySession
      ? theme.palette.warning.main
      : theme.palette.primary.main

  return (
    <BasePage
      title="首页"
      header={
        <Chip
          size="small"
          color={
            isConnected ? 'success' : isBusySession ? 'warning' : 'default'
          }
          variant={isConnected ? 'filled' : 'outlined'}
          label={
            isConnected
              ? `● 已连接${sessionStatus.observedIpv4 ? ` · ${sessionStatus.observedIpv4}` : ''}`
              : isBusySession
                ? '● 正在连接'
                : '○ 未连接'
          }
        />
      }
    >
      <Stack spacing={2} sx={{ pb: 4 }}>
        {/* Hero Session & Essential Mode Cockpit */}
        <Paper
          elevation={0}
          sx={{
            p: 2.5,
            borderRadius: 3,
            border: '1px solid',
            borderColor: alpha(heroAccent, isConnected ? 0.55 : 0.28),
            background: `linear-gradient(135deg, ${alpha(heroAccent, theme.palette.mode === 'dark' ? 0.16 : 0.08)} 0%, ${alpha(theme.palette.background.paper, 0.96)} 65%)`,
          }}
        >
          <Stack spacing={1.75}>
            <Stack
              direction={{ xs: 'column', md: 'row' }}
              spacing={2}
              sx={{
                justifyContent: 'space-between',
                alignItems: { xs: 'stretch', md: 'center' },
              }}
            >
              <Stack spacing={0.5} sx={{ minWidth: 0 }}>
                <Stack
                  direction="row"
                  spacing={1}
                  sx={{ alignItems: 'center', flexWrap: 'wrap' }}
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
                  <Typography variant="h6" sx={{ fontWeight: 700 }} noWrap>
                    {isConnected
                      ? '已连接'
                      : isBusySession
                        ? '正在连接...'
                        : selectedHopNodes.length > 0
                          ? `已选节点：${selectedHopNodes[0].name}`
                          : '先导入订阅，即可一键连接'}
                  </Typography>
                  {isConnected && sessionStatus.observedIpv4 && (
                    <Chip
                      size="small"
                      color="success"
                      variant="outlined"
                      label={`出口 IPv4: ${sessionStatus.observedIpv4}`}
                    />
                  )}
                </Stack>
                <Typography variant="body2" color="text.secondary">
                  {isConnected
                    ? `代理已就绪 · 本地端口 127.0.0.1:${sessionStatus.mixedPort ?? 7897}${sessionStatus.errorCode ? ' · 已保留或恢复之前的连接' : ''}`
                    : topology === 'single'
                      ? '普通代理：直接通过所选高速节点加速访问'
                      : exitHost.trim()
                        ? `链式落地：机场中转 ➔ 静态落地 ${exitHost.trim()}:${exitPort}`
                        : '链式落地：先在下方粘贴或选择落地出口，再选 1 个机场中转节点'}
                </Typography>
              </Stack>

              <Stack
                direction="row"
                spacing={1}
                sx={{ alignItems: 'center', flexShrink: 0 }}
              >
                {connectingSession ? (
                  <Button
                    variant="outlined"
                    color="warning"
                    onClick={() => void handleCancelConnection()}
                    sx={{ borderRadius: 2.5, textTransform: 'none' }}
                  >
                    取消本次连接
                  </Button>
                ) : sessionStatus.phase === 'disconnected' ? (
                  <>
                    <Button
                      variant="outlined"
                      color="success"
                      disabled={nodes.length === 0 || pingingNodes}
                      startIcon={<AutoFixHighRoundedIcon />}
                      onClick={() => void handlePickFastestAuto()}
                      sx={{ borderRadius: 2.5, textTransform: 'none' }}
                    >
                      {pingingNodes ? '测速中...' : '选最快'}
                    </Button>
                    <Button
                      variant="contained"
                      color="primary"
                      size="large"
                      disableElevation
                      disabled={isBusySession}
                      startIcon={<PlayArrowRoundedIcon />}
                      onClick={() => void handleConnectSession()}
                      sx={{
                        px: 3,
                        py: 1.05,
                        borderRadius: 2.5,
                        fontWeight: 700,
                        textTransform: 'none',
                      }}
                    >
                      {connectingSession ? '连接中...' : '一键连接'}
                    </Button>
                  </>
                ) : (
                  <>
                    <Button
                      variant="outlined"
                      color="success"
                      disabled={isBusySession}
                      onClick={() => void handleConnectSession()}
                      sx={{ borderRadius: 2.5, textTransform: 'none' }}
                    >
                      重新应用
                    </Button>
                    <Button
                      variant="contained"
                      color="error"
                      disableElevation
                      disabled={isBusySession}
                      startIcon={<PowerSettingsNewRoundedIcon />}
                      onClick={() => void handleDisconnectSession()}
                      sx={{
                        px: 2.5,
                        borderRadius: 2.5,
                        fontWeight: 700,
                        textTransform: 'none',
                      }}
                    >
                      断开连接
                    </Button>
                  </>
                )}
              </Stack>
            </Stack>

            {isBusySession && <LinearProgress sx={{ borderRadius: 1 }} />}

            {/* Compact Single-Line Route Bar (only shown when nodes or chain selected) */}
            {(selectedHopNodes.length > 0 || topology === 'chain') && (
              <Box
                sx={{
                  px: 1.5,
                  py: 0.9,
                  borderRadius: 2,
                  bgcolor: alpha(
                    theme.palette.background.default,
                    theme.palette.mode === 'dark' ? 0.45 : 0.72,
                  ),
                  border: '1px solid',
                  borderColor: 'divider',
                  display: 'flex',
                  alignItems: 'center',
                  gap: 0.75,
                  flexWrap: 'wrap',
                }}
              >
                <Typography
                  variant="caption"
                  color="text.secondary"
                  sx={{ fontWeight: 600 }}
                >
                  本机 (
                  {enableTunMode
                    ? 'TUN 网卡'
                    : enableSystemProxy
                      ? '系统代理'
                      : '仅端口'}
                  )
                </Typography>
                <ArrowForwardRoundedIcon
                  sx={{ fontSize: 15, color: 'text.disabled' }}
                />
                {selectedHopNodes.length === 0 ? (
                  <Chip
                    size="small"
                    variant="outlined"
                    onClick={() => setActiveSection('nodes')}
                    label="点击下方选择节点"
                  />
                ) : (
                  selectedHopNodes.map((hop, idx) => {
                    const d = delayMap[hop.id]
                    return (
                      <Stack
                        key={hop.id}
                        direction="row"
                        spacing={0.75}
                        sx={{ alignItems: 'center' }}
                      >
                        <Chip
                          size="small"
                          color={engineBadgeColor(hop.engineHint)}
                          onDelete={() =>
                            setSelectedHops((prev) =>
                              prev.filter((id) => id !== hop.id),
                            )
                          }
                          label={`${topology === 'chain' ? `#${idx + 1} ` : ''}${hop.name}${d?.healthy && d.delayMs > 0 ? ` · ${d.delayMs}ms` : ''}`}
                        />
                        <ArrowForwardRoundedIcon
                          sx={{ fontSize: 15, color: 'text.disabled' }}
                        />
                      </Stack>
                    )
                  })
                )}
                <Typography
                  variant="caption"
                  color={
                    topology === 'chain' && exitHost.trim()
                      ? 'warning.main'
                      : 'success.main'
                  }
                  sx={{ fontWeight: 700 }}
                >
                  {topology === 'chain' && exitHost.trim()
                    ? `静态落地 ${exitHost.trim()}:${exitPort}`
                    : preset === 'chinaDirect'
                      ? '智能分流（国内直连）'
                      : '全局代理'}
                </Typography>
              </Box>
            )}

            {/* Essential 2 Pill Groups + Progressive Disclosure Toggle */}
            <Stack
              direction="row"
              spacing={1.25}
              sx={{
                alignItems: 'center',
                justifyContent: 'space-between',
                flexWrap: 'wrap',
                rowGap: 1,
              }}
            >
              <Stack
                direction="row"
                spacing={0.75}
                sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.75 }}
              >
                <Chip
                  clickable
                  color={topology === 'single' ? 'primary' : 'default'}
                  variant={topology === 'single' ? 'filled' : 'outlined'}
                  onClick={() => handleTopologySwitch('single')}
                  label="普通代理"
                />
                <Chip
                  clickable
                  color={topology === 'chain' ? 'primary' : 'default'}
                  variant={topology === 'chain' ? 'filled' : 'outlined'}
                  onClick={() => handleTopologySwitch('chain')}
                  label="链式落地（中转+纯净IP）"
                />
                <Divider orientation="vertical" flexItem sx={{ mx: 0.5 }} />
                <Chip
                  clickable
                  color={preset === 'chinaDirect' ? 'secondary' : 'default'}
                  variant={preset === 'chinaDirect' ? 'filled' : 'outlined'}
                  onClick={() => setPreset('chinaDirect')}
                  label="智能分流（国内直连）"
                />
                <Chip
                  clickable
                  color={preset === 'allProxy' ? 'secondary' : 'default'}
                  variant={preset === 'allProxy' ? 'filled' : 'outlined'}
                  onClick={() => setPreset('allProxy')}
                  label="全局代理"
                />
              </Stack>

              <Button
                size="small"
                variant="text"
                onClick={() => setShowConnectOptions((v) => !v)}
                sx={{ textTransform: 'none', fontWeight: 600 }}
              >
                {showConnectOptions ? '收起连接选项 ▴' : '连接选项 ▾'}
              </Button>
            </Stack>

            <Collapse in={showConnectOptions}>
              <Box
                sx={{
                  pt: 1,
                  px: 1.5,
                  pb: 1,
                  borderRadius: 2,
                  bgcolor: alpha(theme.palette.action.hover, 0.35),
                  display: 'flex',
                  flexWrap: 'wrap',
                  alignItems: 'center',
                  gap: 2,
                }}
              >
                <FormControlLabel
                  sx={{ mr: 0 }}
                  control={
                    <Switch
                      size="small"
                      checked={enableSystemProxy}
                      onChange={(e) => setEnableSystemProxy(e.target.checked)}
                    />
                  }
                  label={
                    <Typography variant="body2">
                      自动设置系统代理（推荐）
                    </Typography>
                  }
                />
                <FormControlLabel
                  sx={{ mr: 0 }}
                  control={
                    <Switch
                      size="small"
                      checked={enableTunMode}
                      onChange={(e) => setEnableTunMode(e.target.checked)}
                    />
                  }
                  label={
                    <Typography variant="body2">
                      TUN 虚拟网卡（需管理员权限）
                    </Typography>
                  }
                />
                <FormControlLabel
                  sx={{ mr: 0 }}
                  control={
                    <Switch
                      size="small"
                      checked={enableUdp}
                      onChange={(e) => setEnableUdp(e.target.checked)}
                    />
                  }
                  label={
                    <Typography variant="body2">允许 UDP / QUIC</Typography>
                  }
                />
                <FormControlLabel
                  sx={{ mr: 0 }}
                  control={
                    <Switch
                      size="small"
                      checked={enableFragment}
                      onChange={(e) => setEnableFragment(e.target.checked)}
                    />
                  }
                  label={
                    <Typography variant="body2">
                      防阻断分片（连接受阻时开启）
                    </Typography>
                  }
                />
              </Box>
            </Collapse>
          </Stack>
        </Paper>

        {(sessionStatus.detail || sessionStatus.tunFallbackReason) && (
          <Alert
            severity={
              sessionStatus.phase === 'recovery_required' ? 'error' : 'info'
            }
            sx={{ borderRadius: 2 }}
          >
            {sessionStatus.detail ??
              formatTunFallbackNotice(sessionStatus.tunFallbackReason)}
          </Alert>
        )}
        {statusMessage && (
          <Alert
            severity="success"
            onClose={() => setStatusMessage(null)}
            sx={{ borderRadius: 2 }}
          >
            {statusMessage}
          </Alert>
        )}
        {errorMessage && (
          <Alert
            severity="error"
            onClose={() => setErrorMessage(null)}
            sx={{ borderRadius: 2 }}
          >
            {errorMessage}
          </Alert>
        )}

        {/* 3 Clean Workspace Tabs */}
        <Paper
          elevation={0}
          sx={{
            px: 1.5,
            borderRadius: 2.5,
            border: '1px solid',
            borderColor: 'divider',
          }}
        >
          <Tabs
            value={activeSection}
            onChange={(_, v: StudioSection) => setActiveSection(v)}
            variant="scrollable"
            scrollButtons="auto"
          >
            <Tab
              value="nodes"
              icon={<RadarRoundedIcon fontSize="small" />}
              iconPosition="start"
              label={`节点与连接 (${eligibleNodes.length})`}
              sx={{ textTransform: 'none', fontWeight: 600, minHeight: 48 }}
            />
            <Tab
              value="unlock_sync"
              icon={<LockOpenRoundedIcon fontSize="small" />}
              iconPosition="start"
              label="解锁检测与同步"
              sx={{ textTransform: 'none', fontWeight: 600, minHeight: 48 }}
            />
            <Tab
              value="advanced"
              icon={<TuneRoundedIcon fontSize="small" />}
              iconPosition="start"
              label="高级与系统工具"
              sx={{ textTransform: 'none', fontWeight: 600, minHeight: 48 }}
            />
          </Tabs>
        </Paper>

        {/* TAB 1: Nodes & One-Step Import */}
        {activeSection === 'nodes' && (
          <Stack spacing={2}>
            {/* Compact Chain Exit Drawer */}
            <Collapse in={topology === 'chain'}>
              <Paper
                elevation={0}
                sx={{
                  p: 2.25,
                  borderRadius: 2.5,
                  border: '1px solid',
                  borderColor: alpha(theme.palette.warning.main, 0.45),
                  bgcolor: alpha(theme.palette.warning.main, 0.05),
                }}
              >
                <Stack spacing={1.5}>
                  <Stack
                    direction={{ xs: 'column', sm: 'row' }}
                    spacing={1}
                    sx={{
                      justifyContent: 'space-between',
                      alignItems: { xs: 'flex-start', sm: 'center' },
                    }}
                  >
                    <Box>
                      <Typography variant="subtitle1" sx={{ fontWeight: 700 }}>
                        链式落地设置
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        {chainGuideMode === 'static_exit'
                          ? '先粘贴并保存纯净 SOCKS5，再在下方选 1 个机场中转节点即可连接'
                          : '在下方依次点选 #1 机场中转节点 和 #2 自建落地节点即可连接'}
                      </Typography>
                    </Box>
                    <Stack direction="row" spacing={0.75}>
                      <Chip
                        size="small"
                        clickable
                        color={
                          chainGuideMode === 'static_exit'
                            ? 'warning'
                            : 'default'
                        }
                        variant={
                          chainGuideMode === 'static_exit'
                            ? 'filled'
                            : 'outlined'
                        }
                        onClick={() => setChainGuideMode('static_exit')}
                        label="静态住宅 SOCKS5"
                      />
                      <Chip
                        size="small"
                        clickable
                        color={
                          chainGuideMode === 'multi_node'
                            ? 'warning'
                            : 'default'
                        }
                        variant={
                          chainGuideMode === 'multi_node'
                            ? 'filled'
                            : 'outlined'
                        }
                        onClick={() => {
                          setChainGuideMode('multi_node')
                          setExitHost('')
                        }}
                        label="双节点串联 (#1 ➔ #2)"
                      />
                    </Stack>
                  </Stack>

                  {chainGuideMode === 'static_exit' && (
                    <Stack spacing={1.25}>
                      {savedExits.length > 0 && (
                        <Stack
                          direction="row"
                          spacing={0.75}
                          sx={{
                            alignItems: 'center',
                            flexWrap: 'wrap',
                            rowGap: 0.75,
                          }}
                        >
                          <Typography
                            variant="caption"
                            color="text.secondary"
                            sx={{ fontWeight: 600 }}
                          >
                            已保存落地：
                          </Typography>
                          {savedExits.map((item) => (
                            <Chip
                              key={item.id}
                              size="small"
                              clickable
                              color={
                                activeSavedExitId === item.id
                                  ? 'warning'
                                  : 'default'
                              }
                              variant={
                                activeSavedExitId === item.id
                                  ? 'filled'
                                  : 'outlined'
                              }
                              onClick={() => handleSelectSavedExit(item)}
                              onDelete={() =>
                                void handleDeleteSavedExitItem(item.id)
                              }
                              label={`${item.label} (${item.host}:${item.port})`}
                            />
                          ))}
                        </Stack>
                      )}

                      <Stack
                        direction={{ xs: 'column', sm: 'row' }}
                        spacing={1}
                        sx={{ alignItems: { xs: 'stretch', sm: 'center' } }}
                      >
                        <TextField
                          size="small"
                          label="粘贴落地信息（ip:端口:账号:密码 或 socks5://账号:密码@ip:端口#备注）"
                          placeholder="例如 154.12.34.56:10800:user:pass"
                          value={quickExitPaste}
                          onChange={(e) => setQuickExitPaste(e.target.value)}
                          sx={{ flex: 1 }}
                        />
                        <Button
                          variant="contained"
                          color="warning"
                          disableElevation
                          onClick={handleSmartParseExit}
                          sx={{
                            borderRadius: 2,
                            textTransform: 'none',
                            flexShrink: 0,
                          }}
                        >
                          识别并保存
                        </Button>
                        <Button
                          size="small"
                          variant="text"
                          onClick={() => setShowManualExitForm((v) => !v)}
                          sx={{ textTransform: 'none', flexShrink: 0 }}
                        >
                          {showManualExitForm ? '收起手动 ▴' : '手动填写 ▾'}
                        </Button>
                      </Stack>

                      <Collapse in={showManualExitForm}>
                        <Stack
                          direction="row"
                          spacing={1}
                          sx={{ flexWrap: 'wrap', rowGap: 1, pt: 0.5 }}
                        >
                          <TextField
                            size="small"
                            label="备注名称"
                            value={exitLabel}
                            onChange={(e) => setExitLabel(e.target.value)}
                            sx={{ width: 150 }}
                          />
                          <TextField
                            size="small"
                            label="IP / 域名"
                            value={exitHost}
                            onChange={(e) => setExitHost(e.target.value)}
                            sx={{ minWidth: 180, flex: 1 }}
                          />
                          <TextField
                            size="small"
                            label="端口"
                            value={exitPort}
                            onChange={(e) => setExitPort(e.target.value)}
                            sx={{ width: 90 }}
                          />
                          <TextField
                            size="small"
                            label="用户名 (选填)"
                            value={exitUsername}
                            onChange={(e) => setExitUsername(e.target.value)}
                            sx={{ width: 140 }}
                          />
                          <TextField
                            size="small"
                            type="password"
                            label="密码 (选填)"
                            value={exitPassword}
                            onChange={(e) => setExitPassword(e.target.value)}
                            sx={{ width: 140 }}
                          />
                          <Button
                            variant="outlined"
                            color="warning"
                            onClick={() => void handleSaveCurrentExit(false)}
                            sx={{ borderRadius: 2, textTransform: 'none' }}
                          >
                            保存此出口
                          </Button>
                          <Button
                            size="small"
                            variant="text"
                            onClick={() => {
                              setActiveSavedExitId(null)
                              setExitLabel('')
                              setExitHost('')
                              setExitPort('1080')
                              setExitUsername('')
                              setExitPassword('')
                            }}
                            sx={{ textTransform: 'none' }}
                          >
                            清空
                          </Button>
                        </Stack>
                      </Collapse>
                    </Stack>
                  )}
                </Stack>
              </Paper>
            </Collapse>

            {/* Unified 1-Box Smart Import Bar */}
            <Paper
              elevation={0}
              sx={{
                p: 2.25,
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
                  <Typography variant="subtitle1" sx={{ fontWeight: 700 }}>
                    导入订阅或节点
                  </Typography>
                  {detectedFormat && (
                    <Chip
                      size="small"
                      color="info"
                      variant="outlined"
                      label={`格式: ${detectedFormat}`}
                    />
                  )}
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
                    onChange={(e) => setRemoteUrl(e.target.value)}
                    sx={{ flex: 1 }}
                  />
                  <Button
                    variant="contained"
                    disableElevation
                    onClick={() => void handleSmartInputImport()}
                    sx={{
                      borderRadius: 2,
                      textTransform: 'none',
                      flexShrink: 0,
                    }}
                  >
                    一键导入
                  </Button>
                  <Button
                    variant="outlined"
                    color="secondary"
                    startIcon={<ContentPasteGoRoundedIcon />}
                    onClick={() => void handleClipboardImport()}
                    sx={{
                      borderRadius: 2,
                      textTransform: 'none',
                      flexShrink: 0,
                    }}
                  >
                    剪贴板导入
                  </Button>
                </Stack>

                <Stack
                  direction="row"
                  spacing={1.5}
                  sx={{ flexWrap: 'wrap', alignItems: 'center' }}
                >
                  <Button
                    size="small"
                    variant="text"
                    component="label"
                    startIcon={<QrCode2RoundedIcon fontSize="small" />}
                    sx={{ textTransform: 'none', px: 0.75 }}
                  >
                    识别二维码图片
                    <input
                      hidden
                      type="file"
                      accept="image/png,image/jpeg,image/gif"
                      onChange={(e) =>
                        void handleQrFileSelected(e.target.files?.[0])
                      }
                    />
                  </Button>
                  <Button
                    size="small"
                    variant="text"
                    onClick={() => {
                      void (async () => {
                        setErrorMessage(null)
                        try {
                          const profs = await getProfiles()
                          if (!profs.current) {
                            setErrorMessage(
                              '左侧“订阅”页暂无激活订阅，请先导入订阅',
                            )
                            return
                          }
                          const yamlText = await readProfileFile(profs.current)
                          const parsed = await omniImportUniversal(yamlText)
                          setNodes(parsed.nodes)
                          setDetectedFormat(parsed.format ?? 'clash-yaml')
                          const firstValid = parsed.nodes.find(
                            (n) => !n.rejection,
                          )
                          setSelectedHops(firstValid ? [firstValid.id] : [])
                          setStatusMessage(
                            `已从“订阅”页同步加载 ${parsed.nodes.length} 个节点`,
                          )
                        } catch (err) {
                          setErrorMessage(String(err))
                        }
                      })()
                    }}
                    sx={{ textTransform: 'none', px: 0.75 }}
                  >
                    同步左侧“订阅”页
                  </Button>
                  <Button
                    size="small"
                    variant="text"
                    onClick={() => setShowRawPaste((v) => !v)}
                    sx={{ textTransform: 'none', px: 0.75 }}
                  >
                    {showRawPaste ? '收起多行文本 ▴' : '粘贴多行 YAML / Base64'}
                  </Button>
                </Stack>

                {quotaInfo && (
                  <Box
                    sx={{
                      p: 1.25,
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
                      <Typography variant="caption" sx={{ fontWeight: 600 }}>
                        订阅流量：已用 {quotaInfo.usedGb} GB /{' '}
                        {quotaInfo.totalGb} GB ({quotaInfo.percent}%)
                      </Typography>
                      {subMeta?.updateIntervalHours ? (
                        <Typography variant="caption" color="text.secondary">
                          每 {subMeta.updateIntervalHours} 小时自动更新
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
                      onChange={(e) => setRawInput(e.target.value)}
                    />
                    <Stack direction="row" spacing={1}>
                      <Button
                        variant="contained"
                        disableElevation
                        onClick={() => void handleImport()}
                        sx={{ borderRadius: 2, textTransform: 'none' }}
                      >
                        解析并导入
                      </Button>
                      <Button
                        variant="text"
                        onClick={() => setRawInput('')}
                        sx={{ textTransform: 'none' }}
                      >
                        清空
                      </Button>
                    </Stack>
                  </Stack>
                </Collapse>
              </Stack>
            </Paper>

            {/* Clean Node Matrix Card */}
            <Paper
              elevation={0}
              sx={{
                p: 2.25,
                borderRadius: 2.5,
                border: '1px solid',
                borderColor: 'divider',
              }}
            >
              {nodes.length === 0 ? (
                <Stack
                  spacing={1.5}
                  sx={{ py: 4, alignItems: 'center', textAlign: 'center' }}
                >
                  <RadarRoundedIcon
                    sx={{ fontSize: 40, color: 'text.disabled' }}
                  />
                  <Typography variant="subtitle1" sx={{ fontWeight: 700 }}>
                    暂无节点
                  </Typography>
                  <Typography variant="body2" color="text.secondary">
                    复制订阅链接或节点分享链后，点击上方「剪贴板导入」即可立即开始。
                  </Typography>
                  <Button
                    variant="contained"
                    disableElevation
                    startIcon={<ContentPasteGoRoundedIcon />}
                    onClick={() => void handleClipboardImport()}
                    sx={{ borderRadius: 2, textTransform: 'none' }}
                  >
                    从剪贴板一键导入
                  </Button>
                </Stack>
              ) : (
                <Stack spacing={1.75}>
                  {/* Toolbar: Search + Speedtest + Pick Fastest */}
                  <Stack
                    direction={{ xs: 'column', sm: 'row' }}
                    spacing={1.25}
                    sx={{
                      justifyContent: 'space-between',
                      alignItems: { xs: 'stretch', sm: 'center' },
                    }}
                  >
                    <TextField
                      size="small"
                      placeholder="搜索节点名称、地区或协议..."
                      value={nodeFilter}
                      onChange={(e) => setNodeFilter(e.target.value)}
                      sx={{ flex: 1, minWidth: 200 }}
                    />
                    <Stack
                      direction="row"
                      spacing={1}
                      sx={{ alignItems: 'center' }}
                    >
                      <Button
                        size="small"
                        variant="outlined"
                        disabled={pingingNodes}
                        startIcon={<SpeedRoundedIcon />}
                        onClick={() => void handleBatchPing()}
                        sx={{ borderRadius: 2, textTransform: 'none' }}
                      >
                        {pingingNodes ? '测速中...' : '一键测速'}
                      </Button>
                      <Button
                        size="small"
                        variant="contained"
                        color="success"
                        disableElevation
                        disabled={pingingNodes}
                        startIcon={<AutoFixHighRoundedIcon />}
                        onClick={() => void handlePickFastestAuto()}
                        sx={{ borderRadius: 2, textTransform: 'none' }}
                      >
                        选最快节点
                      </Button>
                    </Stack>
                  </Stack>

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
                      sx={{ flexWrap: 'wrap' }}
                    >
                      {(
                        [
                          ['all', `全部 (${nodes.length})`],
                          ['fast', '低延迟 (<180ms)'],
                          ['xray', 'VLESS / Xray'],
                          ['selected', `已选 (${selectedHops.length})`],
                        ] as const
                      ).map(([scopeKey, label]) => (
                        <Chip
                          key={scopeKey}
                          size="small"
                          clickable
                          color={nodeScope === scopeKey ? 'primary' : 'default'}
                          variant={
                            nodeScope === scopeKey ? 'filled' : 'outlined'
                          }
                          onClick={() => setNodeScope(scopeKey)}
                          label={label}
                        />
                      ))}
                    </Stack>
                    <FormControlLabel
                      sx={{ mr: 0 }}
                      control={
                        <Checkbox
                          size="small"
                          checked={sortByDelay}
                          onChange={(e) => setSortByDelay(e.target.checked)}
                        />
                      }
                      label={
                        <Typography variant="caption">
                          低延迟优先排序
                        </Typography>
                      }
                    />
                  </Stack>

                  {/* Responsive 2-Column Clean Node Grid */}
                  <Box
                    sx={{
                      display: 'grid',
                      gridTemplateColumns: {
                        xs: '1fr',
                        md: 'repeat(2, minmax(0, 1fr))',
                      },
                      gap: 1.25,
                      maxHeight: 440,
                      overflowY: 'auto',
                      pr: 0.5,
                    }}
                  >
                    {displayedNodes.map((node) => {
                      const hopIndex = selectedHops.indexOf(node.id)
                      const isSelected = hopIndex >= 0
                      const disabled = Boolean(node.rejection)
                      const delay = delayMap[node.id]

                      return (
                        <Paper
                          key={node.id}
                          elevation={0}
                          onClick={() => {
                            if (disabled) return
                            setSelectedHops((prev) =>
                              selectNodeForTopology(prev, node.id, topology),
                            )
                          }}
                          sx={{
                            p: 1.5,
                            borderRadius: 2,
                            cursor: disabled ? 'not-allowed' : 'pointer',
                            opacity: disabled ? 0.58 : 1,
                            border: '1px solid',
                            borderColor: isSelected
                              ? 'primary.main'
                              : 'divider',
                            bgcolor: isSelected
                              ? alpha(
                                  theme.palette.primary.main,
                                  theme.palette.mode === 'dark' ? 0.16 : 0.06,
                                )
                              : 'background.paper',
                            transition:
                              'border-color 0.15s ease, background-color 0.15s ease',
                            '&:hover': disabled
                              ? {}
                              : {
                                  borderColor: 'primary.main',
                                },
                          }}
                        >
                          <Stack spacing={0.5}>
                            <Stack
                              direction="row"
                              spacing={1}
                              sx={{
                                justifyContent: 'space-between',
                                alignItems: 'center',
                              }}
                            >
                              <Stack
                                direction="row"
                                spacing={1}
                                sx={{ alignItems: 'center', minWidth: 0 }}
                              >
                                {isSelected ? (
                                  <CheckCircleRoundedIcon
                                    color="primary"
                                    fontSize="small"
                                  />
                                ) : (
                                  <Box
                                    sx={{
                                      width: 16,
                                      height: 16,
                                      borderRadius: '50%',
                                      border: '1.5px solid',
                                      borderColor: 'text.disabled',
                                      flexShrink: 0,
                                    }}
                                  />
                                )}
                                <Tooltip title={node.name}>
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
                                    color="warning"
                                    label={`#${hopIndex + 1}`}
                                  />
                                )}
                                {delay && (
                                  <Chip
                                    size="small"
                                    color={latencyBadgeColor(delay)}
                                    label={
                                      delay.healthy && delay.delayMs > 0
                                        ? `${delay.delayMs} ms`
                                        : '超时'
                                    }
                                  />
                                )}
                                {!disabled && (
                                  <Tooltip title="分享二维码与 URI">
                                    <IconButton
                                      size="small"
                                      onClick={(e) => {
                                        e.stopPropagation()
                                        void handleShareQr(node)
                                      }}
                                    >
                                      <QrCode2RoundedIcon fontSize="small" />
                                    </IconButton>
                                  </Tooltip>
                                )}
                              </Stack>
                            </Stack>

                            <Typography
                              variant="caption"
                              color="text.secondary"
                              noWrap
                            >
                              {node.protocol.toUpperCase()} · {node.server}:
                              {node.port}
                              {node.rejection
                                ? ` · 不可用 (${node.rejection})`
                                : ''}
                            </Typography>
                          </Stack>
                        </Paper>
                      )
                    })}
                  </Box>
                </Stack>
              )}
            </Paper>
          </Stack>
        )}

        {/* TAB 3: Advanced & System Tools (Merged Anti-DPI, Scripting, Compile Preview & Windows/Rules Tools) */}
        {activeSection === 'advanced' && (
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
              <Stack
                direction="row"
                spacing={1}
                sx={{
                  justifyContent: 'space-between',
                  alignItems: 'center',
                  flexWrap: 'wrap',
                  rowGap: 1,
                }}
              >
                <Stack
                  direction="row"
                  spacing={1}
                  sx={{ alignItems: 'center' }}
                >
                  <VerifiedUserRoundedIcon color="primary" fontSize="small" />
                  <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                    工程调试与模式切换
                  </Typography>
                  {winOptStatus?.isWindows && (
                    <Chip
                      size="small"
                      icon={<BoltRoundedIcon />}
                      color="success"
                      variant="outlined"
                      label={`IPC ${winOptStatus.ipcRoundtripUs} µs`}
                    />
                  )}
                </Stack>
                <Stack direction="row" spacing={1} sx={{ flexWrap: 'wrap' }}>
                  <Button
                    size="small"
                    variant="outlined"
                    onClick={() => void handleCompile()}
                    sx={{ borderRadius: 2, textTransform: 'none' }}
                  >
                    编译预览配置
                  </Button>
                  <Button
                    size="small"
                    variant="outlined"
                    onClick={() => void handleExportBase64()}
                    sx={{ borderRadius: 2, textTransform: 'none' }}
                  >
                    导出 Base64 订阅
                  </Button>
                  <Button
                    size="small"
                    variant="outlined"
                    onClick={() => setWorkspaceMode('simple')}
                    sx={{ borderRadius: 2, textTransform: 'none' }}
                  >
                    旧版严格两跳专列界面
                  </Button>
                </Stack>
              </Stack>
            </Paper>
            <Paper
              elevation={0}
              sx={{
                p: 2.5,
                borderRadius: 2.5,
                border: '1px solid',
                borderColor: 'divider',
              }}
            >
              <Stack spacing={2}>
                <Stack
                  direction={{ xs: 'column', md: 'row' }}
                  spacing={1}
                  sx={{
                    justifyContent: 'space-between',
                    alignItems: { xs: 'flex-start', md: 'center' },
                  }}
                >
                  <Box>
                    <Typography variant="subtitle1" sx={{ fontWeight: 700 }}>
                      Xray 抗审查协处理器（TLS/REALITY Fragment · UDP Noise ·
                      Mux.Cool）
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      启用抗 DPI 特性后，核心编译器将自动拉起本地受控回环 Xray
                      协处理器与 Mihomo 无缝桥接
                    </Typography>
                  </Box>
                  <Stack
                    direction="row"
                    spacing={0.75}
                    sx={{ flexWrap: 'wrap' }}
                  >
                    <Chip
                      size="small"
                      clickable
                      variant="outlined"
                      onClick={() => applyAntiDpiPreset('off')}
                      label="预设：标准直传"
                    />
                    <Chip
                      size="small"
                      clickable
                      color="primary"
                      variant="outlined"
                      onClick={() => applyAntiDpiPreset('light_tls')}
                      label="预设：轻度 TLS 分片"
                    />
                    <Chip
                      size="small"
                      clickable
                      color="secondary"
                      variant="outlined"
                      onClick={() => applyAntiDpiPreset('deep_noise')}
                      label="预设：深度分片 + 噪声"
                    />
                    <Chip
                      size="small"
                      clickable
                      variant="outlined"
                      onClick={() => applyAntiDpiPreset('mux')}
                      label="预设：Mux 并发复用"
                    />
                  </Stack>
                </Stack>

                <Stack
                  direction="row"
                  spacing={2}
                  sx={{ alignItems: 'center', flexWrap: 'wrap' }}
                >
                  <FormControlLabel
                    control={
                      <Checkbox
                        checked={enableFragment}
                        onChange={(e) => setEnableFragment(e.target.checked)}
                      />
                    }
                    label="启用 TLS / REALITY 握手分片 (Fragment)"
                  />
                  <FormControlLabel
                    control={
                      <Checkbox
                        checked={enableNoise}
                        onChange={(e) => setEnableNoise(e.target.checked)}
                      />
                    }
                    label="启用 UDP FinalMask 抗特征噪声"
                  />
                  <FormControlLabel
                    control={
                      <Checkbox
                        checked={enableMux}
                        onChange={(e) => setEnableMux(e.target.checked)}
                      />
                    }
                    label="启用 Mux.Cool 多路复用"
                  />
                </Stack>

                <Collapse in={enableFragment}>
                  <Stack
                    direction="row"
                    spacing={1.5}
                    sx={{ flexWrap: 'wrap', pt: 0.5 }}
                  >
                    <TextField
                      size="small"
                      select
                      label="分片阶段 (Packets)"
                      value={fragmentPackets}
                      onChange={(e) => setFragmentPackets(e.target.value)}
                      sx={{ minWidth: 170 }}
                    >
                      <MenuItem value="tlshello">tlshello (仅握手包)</MenuItem>
                      <MenuItem value="1-3">1-3 (前三个数据包)</MenuItem>
                      <MenuItem value="1-5">1-5 (深度前五包)</MenuItem>
                    </TextField>
                    <TextField
                      size="small"
                      label="单分片字节区间 (Length)"
                      value={fragmentLength}
                      onChange={(e) => setFragmentLength(e.target.value)}
                      sx={{ width: 170 }}
                    />
                    <TextField
                      size="small"
                      label="分片间隔毫秒 (Delay)"
                      value={fragmentDelay}
                      onChange={(e) => setFragmentDelay(e.target.value)}
                      sx={{ width: 170 }}
                    />
                  </Stack>
                </Collapse>

                <Divider />

                <Stack
                  direction={{ xs: 'column', md: 'row' }}
                  spacing={1.5}
                  sx={{ alignItems: { xs: 'stretch', md: 'center' } }}
                >
                  <TextField
                    size="small"
                    label="期望出口 IPv4 强校验（可选，不匹配则拒绝接管系统代理）"
                    placeholder="例如 203.0.113.10（留空则仅观察出口 IPv4）"
                    value={expectedIpv4}
                    onChange={(e) => setExpectedIpv4(e.target.value)}
                    sx={{ flex: 1 }}
                  />
                </Stack>
              </Stack>
            </Paper>

            {/* Guarded Enhance Pipeline */}
            <Paper
              elevation={0}
              sx={{
                p: 2.5,
                borderRadius: 2.5,
                border: '1px solid',
                borderColor: 'divider',
              }}
            >
              <Stack spacing={1.75}>
                <Stack
                  direction="row"
                  sx={{
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    flexWrap: 'wrap',
                    gap: 1,
                  }}
                >
                  <Box>
                    <Typography variant="subtitle1" sx={{ fontWeight: 700 }}>
                      受控配置增强管线（Merge YAML + Boa JS 隔离沙箱）
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      支持覆写分流规则与 DNS
                      细节；内置防篡改守卫自动拦截任何试图绕过固定出口、开启危险入站或关闭
                      TLS 证书校验的脚本
                    </Typography>
                  </Box>
                  <Stack direction="row" spacing={1}>
                    <Button
                      size="small"
                      variant="outlined"
                      onClick={() => void handleCompile()}
                      sx={{ borderRadius: 2, textTransform: 'none' }}
                    >
                      生成基础双核配置
                    </Button>
                    <Button
                      size="small"
                      variant="contained"
                      disableElevation
                      onClick={() => void handlePreviewEnhance()}
                      sx={{ borderRadius: 2, textTransform: 'none' }}
                    >
                      校验并应用增强
                    </Button>
                  </Stack>
                </Stack>

                <Box
                  sx={{
                    display: 'grid',
                    gridTemplateColumns: { xs: '1fr', md: '1fr 1fr' },
                    gap: 1.5,
                  }}
                >
                  <TextField
                    size="small"
                    multiline
                    minRows={4}
                    maxRows={8}
                    label="Merge YAML 覆写片段"
                    placeholder={'rules:\n  - DOMAIN-SUFFIX,openai.com,PROXY'}
                    value={mergeYaml}
                    onChange={(e) => setMergeYaml(e.target.value)}
                    slotProps={{
                      input: {
                        sx: { fontFamily: 'Consolas, monospace', fontSize: 13 },
                      },
                    }}
                  />
                  <TextField
                    size="small"
                    multiline
                    minRows={4}
                    maxRows={8}
                    label="Boa JS 纯函数增强脚本"
                    placeholder={'function main(config) {\n  return config;\n}'}
                    value={jsScript}
                    onChange={(e) => setJsScript(e.target.value)}
                    slotProps={{
                      input: {
                        sx: { fontFamily: 'Consolas, monospace', fontSize: 13 },
                      },
                    }}
                  />
                </Box>

                {compiled && (
                  <Stack spacing={1.25}>
                    <Stack
                      direction="row"
                      sx={{
                        justifyContent: 'space-between',
                        alignItems: 'center',
                      }}
                    >
                      <Alert severity="info" sx={{ flex: 1, py: 0.25 }}>
                        调度模式：<strong>{compiled.engineMode}</strong> ·
                        主策略组：
                        {compiled.primaryGroup}
                      </Alert>
                      <Button
                        size="small"
                        onClick={() => setShowCompiledPreview((v) => !v)}
                        sx={{ ml: 1, textTransform: 'none' }}
                      >
                        {showCompiledPreview
                          ? '收起产物 JSON'
                          : '查看产物 JSON'}
                      </Button>
                    </Stack>
                    <Collapse in={showCompiledPreview}>
                      <Stack spacing={1.25}>
                        {compiled.xrayConfig && (
                          <TextField
                            label="受控 Xray 协处理器配置 (JSON)"
                            multiline
                            maxRows={6}
                            value={compiled.xrayConfig}
                            slotProps={{
                              input: {
                                readOnly: true,
                                sx: {
                                  fontFamily: 'Consolas, monospace',
                                  fontSize: 12,
                                },
                              },
                            }}
                          />
                        )}
                        {compiled.mihomoConfig && (
                          <TextField
                            label="Mihomo 主控路由配置 (JSON)"
                            multiline
                            maxRows={6}
                            value={compiled.mihomoConfig}
                            slotProps={{
                              input: {
                                readOnly: true,
                                sx: {
                                  fontFamily: 'Consolas, monospace',
                                  fontSize: 12,
                                },
                              },
                            }}
                          />
                        )}
                      </Stack>
                    </Collapse>
                  </Stack>
                )}
              </Stack>
            </Paper>

            {winOptStatus?.isWindows && (
              <Paper
                elevation={0}
                sx={{
                  p: 2.5,
                  borderRadius: 2.5,
                  border: '1px solid',
                  borderColor: 'divider',
                }}
              >
                <Stack spacing={2}>
                  <Typography variant="subtitle1" sx={{ fontWeight: 700 }}>
                    Windows 10/11 原生系统级加速遥测与工具箱
                  </Typography>

                  <Box
                    sx={{
                      display: 'grid',
                      gridTemplateColumns: {
                        xs: '1fr',
                        sm: 'repeat(2, 1fr)',
                        md: 'repeat(4, 1fr)',
                      },
                      gap: 1.25,
                    }}
                  >
                    <Paper variant="outlined" sx={{ p: 1.5, borderRadius: 2 }}>
                      <Typography variant="caption" color="text.secondary">
                        持久化 IPC 管道延迟
                      </Typography>
                      <Typography variant="h6" sx={{ fontWeight: 800 }}>
                        {winOptStatus.ipcRoundtripUs} µs
                      </Typography>
                      <Typography variant="caption" color="success.main">
                        Worker PID: {winOptStatus.persistentWorkerPid ?? '-'}
                      </Typography>
                    </Paper>

                    <Paper variant="outlined" sx={{ p: 1.5, borderRadius: 2 }}>
                      <Typography variant="caption" color="text.secondary">
                        Wintun 内核网络栈
                      </Typography>
                      <Typography variant="h6" sx={{ fontWeight: 800 }}>
                        {winOptStatus.tunStackMode.toUpperCase()}
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        大核 QoS PIDs:{' '}
                        {winOptStatus.boostedDataplanePids.length > 0
                          ? winOptStatus.boostedDataplanePids.join(', ')
                          : '待连接激活'}
                      </Typography>
                    </Paper>

                    <Paper variant="outlined" sx={{ p: 1.5, borderRadius: 2 }}>
                      <Typography variant="caption" color="text.secondary">
                        Modern Standby / 切网自愈
                      </Typography>
                      <Typography variant="h6" sx={{ fontWeight: 800 }}>
                        {winOptStatus.autoHealCount} 次
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        {winOptStatus.lastAutoHealTrigger ??
                          '实时监听电源与网卡事件'}
                      </Typography>
                    </Paper>

                    <Paper variant="outlined" sx={{ p: 1.5, borderRadius: 2 }}>
                      <Typography variant="caption" color="text.secondary">
                        UWP 应用回环豁免
                      </Typography>
                      <Typography variant="h6" sx={{ fontWeight: 800 }}>
                        {winOptStatus.uwpExemptCount} 项
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        Microsoft Store / Xbox / Copilot
                      </Typography>
                    </Paper>
                  </Box>

                  <Stack
                    direction="row"
                    spacing={1.25}
                    sx={{ flexWrap: 'wrap' }}
                  >
                    <Button
                      size="small"
                      variant="outlined"
                      onClick={() => void handleRefreshWinOpt()}
                      sx={{ borderRadius: 2, textTransform: 'none' }}
                    >
                      重测微秒级 IPC 延迟
                    </Button>
                    <Button
                      size="small"
                      variant="contained"
                      color="secondary"
                      disableElevation
                      startIcon={<DnsRoundedIcon />}
                      onClick={() => void handleFlushWinDns()}
                      sx={{ borderRadius: 2, textTransform: 'none' }}
                    >
                      秒刷 Windows DNS 缓存
                    </Button>
                    <Button
                      size="small"
                      variant="outlined"
                      disabled={loadingUwp}
                      onClick={() => void handleLoadUwpContainers()}
                      sx={{ borderRadius: 2, textTransform: 'none' }}
                    >
                      {loadingUwp ? '扫描注册表中...' : '管理 UWP 应用回环豁免'}
                    </Button>
                    <Button
                      size="small"
                      variant={
                        winOptStatus.urlSchemesRegistered
                          ? 'contained'
                          : 'outlined'
                      }
                      color={
                        winOptStatus.urlSchemesRegistered
                          ? 'success'
                          : 'primary'
                      }
                      disableElevation
                      onClick={() =>
                        void handleToggleUrlSchemes(
                          !winOptStatus.urlSchemesRegistered,
                        )
                      }
                      sx={{ borderRadius: 2, textTransform: 'none' }}
                    >
                      {winOptStatus.urlSchemesRegistered
                        ? '已关联浏览器一键导入协议 (点击解除)'
                        : '关联浏览器协议 (omniproxy:// · clash:// · v2rayng://)'}
                    </Button>
                  </Stack>

                  {uwpContainers.length > 0 && (
                    <Stack spacing={1}>
                      <TextField
                        size="small"
                        placeholder="搜索 UWP 应用名称、PackageFamily 或 SID..."
                        value={uwpFilter}
                        onChange={(e) => setUwpFilter(e.target.value)}
                      />
                      <Stack
                        spacing={0.75}
                        sx={{ maxHeight: 220, overflowY: 'auto' }}
                      >
                        {filteredUwpContainers.slice(0, 60).map((item) => (
                          <Paper
                            key={item.sid}
                            variant="outlined"
                            sx={{
                              px: 1.5,
                              py: 0.9,
                              borderRadius: 1.5,
                              display: 'flex',
                              alignItems: 'center',
                              justifyContent: 'space-between',
                            }}
                          >
                            <Box sx={{ minWidth: 0, pr: 1 }}>
                              <Typography
                                variant="body2"
                                sx={{ fontWeight: 600 }}
                                noWrap
                              >
                                {item.displayName || item.packageFamily}
                              </Typography>
                              <Typography
                                variant="caption"
                                color="text.secondary"
                                noWrap
                              >
                                {item.packageFamily} · {item.sid}
                              </Typography>
                            </Box>
                            <Button
                              size="small"
                              variant={
                                item.loopbackExempt ? 'contained' : 'outlined'
                              }
                              color={
                                item.loopbackExempt ? 'warning' : 'primary'
                              }
                              disableElevation
                              onClick={() =>
                                void handleToggleUwpLoopback(
                                  item,
                                  !item.loopbackExempt,
                                )
                              }
                              sx={{ borderRadius: 1.5, textTransform: 'none' }}
                            >
                              {item.loopbackExempt
                                ? '取消豁免'
                                : '允许回环代理'}
                            </Button>
                          </Paper>
                        ))}
                      </Stack>
                    </Stack>
                  )}
                </Stack>
              </Paper>
            )}

            {/* Ed25519 Signed Rule Hot-Update */}
            <Paper
              elevation={0}
              sx={{
                p: 2.5,
                borderRadius: 2.5,
                border: '1px solid',
                borderColor: 'divider',
              }}
            >
              <Stack spacing={1.75}>
                <Box>
                  <Typography variant="subtitle1" sx={{ fontWeight: 700 }}>
                    Ed25519 (omnisign / Minisign) 验签规则库原子热更新
                  </Typography>
                  <Typography variant="caption" color="text.secondary">
                    严格验证离线 Ed25519 签名与 SHA-256 摘要，杜绝恶意 CDN
                    投毒篡改 geoip.dat / geosite.dat
                  </Typography>
                </Box>
                <Stack direction="row" spacing={1.5} sx={{ flexWrap: 'wrap' }}>
                  <TextField
                    size="small"
                    label="签名清单 HTTPS 地址 (SHA256SUMS.txt)"
                    placeholder="https://rules.example.com/SHA256SUMS.txt"
                    value={ruleManifestUrl}
                    onChange={(e) => setRuleManifestUrl(e.target.value)}
                    sx={{ flex: 1, minWidth: 260 }}
                  />
                  <TextField
                    size="small"
                    label="omnisign / Minisign Ed25519 公钥"
                    placeholder="RWQ..."
                    value={rulePubKey}
                    onChange={(e) => setRulePubKey(e.target.value)}
                    sx={{ flex: 1, minWidth: 240 }}
                  />
                </Stack>
                <Stack direction="row" spacing={1.5} sx={{ flexWrap: 'wrap' }}>
                  <TextField
                    size="small"
                    label="geoip.dat HTTPS 地址"
                    placeholder="https://rules.example.com/geoip.dat"
                    value={ruleGeoipUrl}
                    onChange={(e) => setRuleGeoipUrl(e.target.value)}
                    sx={{ flex: 1, minWidth: 260 }}
                  />
                  <TextField
                    size="small"
                    label="geosite.dat HTTPS 地址"
                    placeholder="https://rules.example.com/geosite.dat"
                    value={ruleGeositeUrl}
                    onChange={(e) => setRuleGeositeUrl(e.target.value)}
                    sx={{ flex: 1, minWidth: 260 }}
                  />
                  <Button
                    variant="contained"
                    disableElevation
                    disabled={updatingRules}
                    onClick={() => void handleSignedRuleUpdate()}
                    sx={{ borderRadius: 2, textTransform: 'none' }}
                  >
                    {updatingRules ? '验签拉取中...' : '验签并原子热更新'}
                  </Button>
                </Stack>
              </Stack>
            </Paper>
          </Stack>
        )}

        {/* TAB 2: AI / Streaming Unlock Matrix & Cross-Device E2E Sync */}
        {activeSection === 'unlock_sync' && (
          <Stack spacing={2}>
            <Paper
              elevation={0}
              sx={{
                p: 2.5,
                borderRadius: 2.5,
                border: '1px solid',
                borderColor: 'divider',
              }}
            >
              <Stack spacing={2}>
                <Stack
                  direction={{ xs: 'column', md: 'row' }}
                  spacing={1.5}
                  sx={{
                    justifyContent: 'space-between',
                    alignItems: { xs: 'stretch', md: 'center' },
                  }}
                >
                  <Box>
                    <Typography variant="subtitle1" sx={{ fontWeight: 700 }}>
                      AI 大模型与流媒体解锁测试（不改变系统代理）
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      在独立沙箱端口实测
                      ChatGPT、Claude、Gemini、Netflix、Disney+
                      解锁状态与落地区域
                    </Typography>
                  </Box>
                  <Button
                    variant="contained"
                    color="secondary"
                    disableElevation
                    disabled={probingUnlock}
                    onClick={() => void handlePrecheckCandidateSandbox()}
                    sx={{
                      borderRadius: 2,
                      textTransform: 'none',
                      flexShrink: 0,
                    }}
                  >
                    {probingUnlock ? '沙箱检测中...' : '一键沙箱预检当前节点'}
                  </Button>
                </Stack>

                <Stack
                  direction="row"
                  spacing={1.25}
                  sx={{ alignItems: 'center', flexWrap: 'wrap' }}
                >
                  <TextField
                    size="small"
                    label="本地 SOCKS5 探测端口"
                    value={probeSocksAddr}
                    onChange={(e) => setProbeSocksAddr(e.target.value)}
                    sx={{ width: 220 }}
                  />
                  <Button
                    variant="outlined"
                    disabled={probingUnlock}
                    onClick={() => void handleProbeUnlock()}
                    sx={{ borderRadius: 2, textTransform: 'none' }}
                  >
                    探测该端口
                  </Button>
                </Stack>

                {probingUnlock && <LinearProgress sx={{ borderRadius: 1 }} />}

                {unlockResults.length > 0 && (
                  <Box
                    sx={{
                      display: 'grid',
                      gridTemplateColumns: {
                        xs: '1fr',
                        sm: 'repeat(2, 1fr)',
                        md: 'repeat(3, 1fr)',
                      },
                      gap: 1.25,
                    }}
                  >
                    {unlockResults.map((item) => {
                      const unlocked = item.status === 'unlocked'
                      const risky = item.status === 'risky_challenge'
                      return (
                        <Paper
                          key={item.service}
                          variant="outlined"
                          sx={{
                            p: 1.5,
                            borderRadius: 2,
                            borderColor: unlocked
                              ? alpha(theme.palette.success.main, 0.5)
                              : risky
                                ? alpha(theme.palette.warning.main, 0.5)
                                : 'divider',
                          }}
                        >
                          <Stack
                            direction="row"
                            sx={{
                              justifyContent: 'space-between',
                              alignItems: 'center',
                            }}
                          >
                            <Typography
                              variant="subtitle2"
                              sx={{ fontWeight: 700 }}
                            >
                              {item.service}
                            </Typography>
                            <Chip
                              size="small"
                              color={
                                unlocked
                                  ? 'success'
                                  : risky
                                    ? 'warning'
                                    : 'error'
                              }
                              label={
                                unlocked
                                  ? `已解锁${item.region ? ` · ${item.region}` : ''}`
                                  : risky
                                    ? '风控验证'
                                    : '未解锁'
                              }
                            />
                          </Stack>
                          <Typography variant="caption" color="text.secondary">
                            延迟：{item.latencyMs} ms · {item.status}
                          </Typography>
                        </Paper>
                      )
                    })}
                  </Box>
                )}
              </Stack>
            </Paper>

            {/* Cross-Device Encrypted Sync */}
            <Paper
              elevation={0}
              sx={{
                p: 2.5,
                borderRadius: 2.5,
                border: '1px solid',
                borderColor: 'divider',
              }}
            >
              <Stack spacing={2}>
                <Stack
                  direction="row"
                  spacing={1}
                  sx={{ alignItems: 'center' }}
                >
                  <CloudSyncRoundedIcon color="primary" />
                  <Box>
                    <Typography variant="subtitle1" sx={{ fontWeight: 700 }}>
                      电脑与手机加密配置同步（OMNISYNC1）
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      使用口令生成加密信封，可在 Windows、Android 手机与 Android
                      TV 之间安全迁移节点与落地配置
                    </Typography>
                  </Box>
                </Stack>

                <Stack direction="row" spacing={1.5} sx={{ flexWrap: 'wrap' }}>
                  <TextField
                    size="small"
                    type="password"
                    label="加密口令（至少 8 位）"
                    value={syncPassphrase}
                    onChange={(e) => setSyncPassphrase(e.target.value)}
                    sx={{ minWidth: 200 }}
                  />
                  <TextField
                    size="small"
                    label="HTTPS WebDAV 地址（可选）"
                    placeholder="https://dav.example.com/omniproxy/sync.enc"
                    value={webdavUrl}
                    onChange={(e) => setWebdavUrl(e.target.value)}
                    sx={{ flex: 1, minWidth: 240 }}
                  />
                  <TextField
                    size="small"
                    label="WebDAV 用户名"
                    value={webdavUser}
                    onChange={(e) => setWebdavUser(e.target.value)}
                    sx={{ width: 150 }}
                  />
                  <TextField
                    size="small"
                    type="password"
                    label="WebDAV 密码"
                    value={webdavPass}
                    onChange={(e) => setWebdavPass(e.target.value)}
                    sx={{ width: 150 }}
                  />
                </Stack>

                <Stack direction="row" spacing={1.25} sx={{ flexWrap: 'wrap' }}>
                  <Button
                    variant="outlined"
                    onClick={() => void handleSealLocal()}
                    sx={{ borderRadius: 2, textTransform: 'none' }}
                  >
                    生成加密信封
                  </Button>
                  <Button
                    variant="outlined"
                    onClick={() => void handleOpenLocal()}
                    sx={{ borderRadius: 2, textTransform: 'none' }}
                  >
                    从信封恢复
                  </Button>
                  <Button
                    variant="contained"
                    disableElevation
                    onClick={() => void handleWebDavPush()}
                    sx={{ borderRadius: 2, textTransform: 'none' }}
                  >
                    推送至 WebDAV
                  </Button>
                  <Button
                    variant="contained"
                    color="secondary"
                    disableElevation
                    onClick={() => void handleWebDavPull()}
                    sx={{ borderRadius: 2, textTransform: 'none' }}
                  >
                    从 WebDAV 恢复
                  </Button>
                </Stack>

                <TextField
                  multiline
                  minRows={2}
                  maxRows={4}
                  placeholder="OMNISYNC1 加密信封 JSON"
                  value={syncBundleText}
                  onChange={(e) => setSyncBundleText(e.target.value)}
                  slotProps={{
                    input: {
                      sx: { fontFamily: 'Consolas, monospace', fontSize: 12 },
                    },
                  }}
                />
              </Stack>
            </Paper>
          </Stack>
        )}
      </Stack>

      <Dialog open={Boolean(qrUri)} onClose={() => setQrUri(null)}>
        <DialogTitle>节点分享二维码（OmniProxy / v2rayNG 兼容）</DialogTitle>
        <DialogContent>
          {qrUri && (
            <Stack spacing={2} sx={{ pt: 1, alignItems: 'center' }}>
              <Box
                sx={{
                  p: 2,
                  bgcolor: '#ffffff',
                  borderRadius: 2,
                  display: 'inline-flex',
                }}
              >
                <QRCodeSVG value={qrUri} size={220} />
              </Box>
              <TextField
                fullWidth
                multiline
                maxRows={4}
                value={qrUri}
                slotProps={{ input: { readOnly: true } }}
              />
            </Stack>
          )}
        </DialogContent>
        <DialogActions>
          <Button
            onClick={() => {
              if (qrUri) {
                void navigator.clipboard.writeText(qrUri)
                setStatusMessage('已复制节点分享 URI 至剪贴板')
              }
            }}
          >
            复制 URI
          </Button>
          <Button onClick={() => setQrUri(null)}>关闭</Button>
        </DialogActions>
      </Dialog>
    </BasePage>
  )
}

export default OmniStudioPage
