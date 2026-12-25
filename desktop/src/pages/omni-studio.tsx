import AutoFixHighRoundedIcon from '@mui/icons-material/AutoFixHighRounded'
import BoltRoundedIcon from '@mui/icons-material/BoltRounded'
import ContentPasteGoRoundedIcon from '@mui/icons-material/ContentPasteGoRounded'
import GridViewRoundedIcon from '@mui/icons-material/GridViewRounded'
import PublicRoundedIcon from '@mui/icons-material/PublicRounded'
import ShieldRoundedIcon from '@mui/icons-material/ShieldRounded'
import SpeedRoundedIcon from '@mui/icons-material/SpeedRounded'
import SyncRoundedIcon from '@mui/icons-material/SyncRounded'
import WifiTetheringRoundedIcon from '@mui/icons-material/WifiTetheringRounded'
import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Paper,
  Stack,
  TextField,
  Typography,
} from '@mui/material'
import { alpha, useTheme } from '@mui/material/styles'
import { QRCodeSVG } from 'qrcode.react'
import { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router'

import { BasePage } from '@/components/base'
import {
  applyShieldGearPreset,
  assignChainHopRole,
  captureSessionSnapshot,
  computeStagedSessionDiff,
  deriveShieldGear,
  detectNodeRegion,
  diagnoseSessionErrorSlot,
  extractDeepLinkTarget,
  filterAndSortNodes,
  formatConflictBannerDetail,
  formatEngineModeLabel,
  formatSubscriptionQuota,
  formatTunFallbackNotice,
  type HopRemedyKind,
  type NodeRegionCode,
  parseQuickExitLine,
  partitionSubscriptionNodes,
  pickFastestHealthyNodeId,
  type QuickNodeScope,
  selectNodeForTopology,
  type ShieldGear,
} from '@/components/omni-studio/helpers'
import { InspectorPanel } from '@/components/omni-studio/inspector-panel'
import { NodeMatrixPanel } from '@/components/omni-studio/node-matrix-panel'
import { RelayTopologyBar } from '@/components/omni-studio/relay-topology-bar'
import {
  getStudioStore,
  patchStudioStore,
  useStudioStore,
} from '@/components/omni-studio/studio-store'
import type {
  OmniNode,
  OmniNodeDelayResult,
  OmniProxyConflictReport,
  OmniSavedExitProfile,
  OmniTunServiceStatus,
} from '@/services/bindings'
import {
  getProfiles,
  omniBatchPing,
  omniCancelConnection,
  omniConnectSession,
  omniDecodeQrImage,
  omniDeleteSavedExit,
  omniDisconnectSession,
  omniExportNodeUri,
  omniImportRemoteUrl,
  omniImportUniversal,
  omniLoadSavedExits,
  omniLoadStudioVault,
  omniSaveExitProfile,
  omniSaveStudioVault,
  omniTakePendingDeepLinks,
  omniWinDetectProxyConflicts,
  omniWinGetTunServiceStatus,
  omniWinInstallTunService,
  omniWinTakeoverProxyConflicts,
  readProfileFile,
} from '@/services/cmds'
import { errorDetail } from '@/services/notice-service'
import { useAppReads, useOmniSession } from '@/store/app-store-context'

interface ConnectOverrides {
  topology?: 'single' | 'chain'
  selectedHops?: string[]
  allowInsecureTls?: boolean
}

const OmniStudioPage = () => {
  const theme = useTheme()
  const isDark = theme.palette.mode !== 'light'
  const navigate = useNavigate()
  const studio = useStudioStore()
  const sessionReads = useAppReads()
  const sessionStatus = useOmniSession() ?? {
    phase: 'disconnected',
    revision: 0,
  }
  const setSessionStatus = sessionReads.acceptOmniSession

  const [showRawPaste, setShowRawPaste] = useState(false)
  const [showManualExitForm, setShowManualExitForm] = useState(false)
  const [regionFilter, setRegionFilter] = useState<NodeRegionCode>('ALL')
  const [nodeFilter, setNodeFilter] = useState('')
  const [nodeScope, setNodeScope] = useState<QuickNodeScope>('all')
  const [quickExitPaste, setQuickExitPaste] = useState('')
  const [chainGuideMode, setChainGuideMode] = useState<
    'static_exit' | 'multi_node'
  >('static_exit')

  const [pingingNodes, setPingingNodes] = useState(false)
  const [connectingSession, setConnectingSession] = useState(false)
  const [disconnectingSession, setDisconnectingSession] = useState(false)
  const [tunServiceStatus, setTunServiceStatus] =
    useState<OmniTunServiceStatus | null>(null)
  const [tunServiceBusy, setTunServiceBusy] = useState(false)
  const [conflictReport, setConflictReport] =
    useState<OmniProxyConflictReport | null>(null)
  const [takingOverConflicts, setTakingOverConflicts] = useState(false)
  const [qrUri, setQrUri] = useState<string | null>(null)
  const [statusMessage, setStatusMessage] = useState<string | null>(null)
  const [errorMessage, setErrorMessage] = useState<string | null>(null)

  // Startup initialization: deep links, DPAPI saved exits vault, and active subscription auto-sync
  useEffect(() => {
    const consumeDeepLinks = async () => {
      const pending = await omniTakePendingDeepLinks().catch(() => [])
      if (pending.length === 0) return
      const latest = pending[pending.length - 1]
      const target = extractDeepLinkTarget(latest)
      if (target.kind === 'remote') {
        const res = await omniImportRemoteUrl(target.value, true)
        const { cleanNodes: importedClean } = partitionSubscriptionNodes(
          res.nodes,
        )
        patchStudioStore({
          remoteUrl: target.value,
          nodes: res.nodes,
          subMeta: res.metadata,
          detectedFormat: res.format ?? 'clash-yaml',
          selectedHops: importedClean[0] ? [importedClean[0].id] : [],
        })
        setStatusMessage(`已响应外部协议唤起并拉取 ${importedClean.length} 个可用节点`)
      } else {
        const res = await omniImportUniversal(target.value)
        const { cleanNodes: importedClean } = partitionSubscriptionNodes(
          res.nodes,
        )
        patchStudioStore({
          rawInput: target.value,
          nodes: res.nodes,
          detectedFormat: res.format ?? 'uri-list',
          selectedHops: importedClean[0] ? [importedClean[0].id] : [],
        })
        setStatusMessage(`已响应外部协议唤起并解析 ${importedClean.length} 个可用节点`)
      }
    }

    void consumeDeepLinks()
    void omniWinDetectProxyConflicts()
      .then(setConflictReport)
      .catch(() => {})
    const onFocus = () => {
      void consumeDeepLinks()
      void omniWinDetectProxyConflicts()
        .then(setConflictReport)
        .catch(() => {})
    }
    window.addEventListener('focus', onFocus)

    void omniWinGetTunServiceStatus()
      .then(setTunServiceStatus)
      .catch(() => {})

    void omniLoadSavedExits()
      .then((vault) => {
        const cur = getStudioStore()
        const chosen =
          vault.items.find((it) => it.id === vault.activeId) ?? vault.items[0]
        if (chosen) {
          patchStudioStore({
            savedExits: vault.items,
            activeSavedExitId: cur.activeSavedExitId ?? chosen.id,
            exitHost: cur.exitHost.trim() ? cur.exitHost : chosen.host,
            exitPort:
              cur.exitPort.trim() && cur.exitPort !== '1080'
                ? cur.exitPort
                : String(chosen.port),
            exitUsername: cur.exitUsername || chosen.username,
            exitPassword: cur.exitPassword || chosen.password,
            exitLabel: cur.exitLabel || chosen.label,
            expectedIpv4: cur.expectedIpv4.trim()
              ? cur.expectedIpv4
              : (chosen.expectedIpv4 ?? ''),
          })
        } else {
          patchStudioStore({ savedExits: vault.items })
        }
      })
      .catch(() => {})

    if (getStudioStore().nodes.length === 0) {
      void (async () => {
        try {
          const vault = await omniLoadStudioVault().catch(() => null)
          if (vault && vault.nodes.length > 0) {
            const { cleanNodes: restoredClean } = partitionSubscriptionNodes(
              vault.nodes,
            )
            patchStudioStore((prev) => {
              if (prev.nodes.length > 0) return {}
              const validHops = vault.selectedHops.filter((id) =>
                restoredClean.some((n) => n.id === id),
              )
              return {
                profileName: vault.profileName || prev.profileName,
                remoteUrl: vault.remoteUrl || prev.remoteUrl,
                detectedFormat: vault.detectedFormat ?? prev.detectedFormat,
                subMeta: vault.subMeta ?? prev.subMeta,
                nodes: vault.nodes,
                selectedHops:
                  validHops.length > 0
                    ? validHops
                    : restoredClean[0]
                      ? [restoredClean[0].id]
                      : [],
              }
            })
            return
          }

          const profs = await getProfiles()
          if (!profs.current) return
          const activeItem = profs.items?.find((it) => it.uid === profs.current)
          const yamlText = await readProfileFile(profs.current)
          if (!yamlText.trim()) return
          const parsed = await omniImportUniversal(yamlText)
          if (parsed.nodes.length === 0) return
          const { cleanNodes: importedClean } = partitionSubscriptionNodes(
            parsed.nodes,
          )
          patchStudioStore((prev) => {
            if (prev.nodes.length > 0) return {}
            return {
              profileName: activeItem?.name ?? '',
              nodes: parsed.nodes,
              detectedFormat: parsed.format ?? 'clash-yaml',
              selectedHops:
                prev.selectedHops.length > 0
                  ? prev.selectedHops
                  : importedClean[0]
                    ? [importedClean[0].id]
                    : [],
            }
          })
        } catch {
          // ignore silent startup sync when no active profile exists yet
        }
      })()
    }

    return () => window.removeEventListener('focus', onFocus)
  }, [])

  // Persist nodes & selected hops in DPAPI-encrypted studio vault so restarts keep all imported state
  useEffect(() => {
    if (studio.nodes.length === 0) return
    const timer = window.setTimeout(() => {
      void omniSaveStudioVault({
        profileName: studio.profileName,
        remoteUrl: studio.remoteUrl,
        detectedFormat: studio.detectedFormat,
        subMeta: studio.subMeta,
        nodes: studio.nodes,
        selectedHops: studio.selectedHops,
      }).catch(() => {})
    }, 250)
    return () => window.clearTimeout(timer)
  }, [
    studio.detectedFormat,
    studio.nodes,
    studio.profileName,
    studio.remoteUrl,
    studio.selectedHops,
    studio.subMeta,
  ])

  const { cleanNodes, incompatibleNodes, infoAnnouncements } = useMemo(
    () => partitionSubscriptionNodes(studio.nodes),
    [studio.nodes],
  )

  const displayedNodes = useMemo(() => {
    const regionFiltered =
      regionFilter === 'ALL'
        ? cleanNodes
        : cleanNodes.filter(
            (n) => detectNodeRegion(n.name).code === regionFilter,
          )
    const sorted = filterAndSortNodes(
      regionFiltered,
      nodeFilter,
      studio.sortByDelay,
      studio.delayMap,
    )
    return sorted.filter((n) => {
      if (nodeScope === 'selected') return studio.selectedHops.includes(n.id)
      if (nodeScope === 'xray') {
        return n.engineHint === 'xray' || n.protocol.toLowerCase() === 'vless'
      }
      if (nodeScope === 'fast') {
        const d = studio.delayMap[n.id]
        return Boolean(d?.healthy && d.delayMs > 0 && d.delayMs < 180)
      }
      return true
    })
  }, [
    cleanNodes,
    nodeFilter,
    nodeScope,
    regionFilter,
    studio.delayMap,
    studio.selectedHops,
    studio.sortByDelay,
  ])

  const zenQuickNodes = useMemo(() => {
    const sorted = filterAndSortNodes(
      cleanNodes,
      '',
      true,
      studio.delayMap,
    )
    const selectedSet = new Set(studio.selectedHops)
    const prioritized = [
      ...sorted.filter((n) => selectedSet.has(n.id)),
      ...sorted.filter((n) => !selectedSet.has(n.id)),
    ]
    return prioritized.slice(0, 10)
  }, [cleanNodes, studio.delayMap, studio.selectedHops])

  const selectedHopNodes = useMemo(
    () =>
      studio.selectedHops
        .map((id) => cleanNodes.find((n) => n.id === id))
        .filter((n): n is OmniNode => Boolean(n)),
    [cleanNodes, studio.selectedHops],
  )

  const isConnected = sessionStatus.phase === 'connected'
  const isBusySession =
    connectingSession ||
    disconnectingSession ||
    sessionStatus.phase === 'connecting' ||
    sessionStatus.phase === 'probing'
  const quotaInfo = formatSubscriptionQuota(studio.subMeta)

  const shieldGear = deriveShieldGear({
    enableSystemProxy: studio.enableSystemProxy,
    enableTunMode: studio.enableTunMode,
    enableUdp: studio.enableUdp,
    blockQuic: studio.blockQuic,
  })

  const draftSnapshot = useMemo(() => captureSessionSnapshot(studio), [studio])

  useEffect(() => {
    if (isConnected && !studio.committedSession) {
      patchStudioStore({ committedSession: draftSnapshot })
    } else if (sessionStatus.phase === 'disconnected' && studio.committedSession) {
      patchStudioStore({ committedSession: null })
    }
  }, [draftSnapshot, isConnected, sessionStatus.phase, studio.committedSession])

  const stagedDiff = useMemo(
    () =>
      computeStagedSessionDiff(
        isConnected,
        studio.committedSession,
        draftSnapshot,
        selectedHopNodes[0]?.name,
      ),
    [draftSnapshot, isConnected, selectedHopNodes, studio.committedSession],
  )

  const liveHopName = useMemo(() => {
    const committedId = studio.committedSession?.selectedHops[0]
    if (!committedId) return undefined
    return cleanNodes.find((n) => n.id === committedId)?.name
  }, [cleanNodes, studio.committedSession])

  const hopFault = useMemo(
    () =>
      diagnoseSessionErrorSlot(
        errorMessage,
        selectedHopNodes.some((n) => n.declaredInsecureTls),
        studio.allowInsecureTls,
        studio.topology,
      ),
    [
      errorMessage,
      selectedHopNodes,
      studio.allowInsecureTls,
      studio.topology,
    ],
  )

  const handleTopologySwitch = (nextTopology: 'single' | 'chain') => {
    patchStudioStore((prev) => ({
      topology: nextTopology,
      activeSlot: nextTopology === 'chain' ? 'hop2' : 'hop1',
      selectedHops:
        nextTopology === 'single' && prev.selectedHops.length > 1
          ? [prev.selectedHops[0]]
          : prev.selectedHops,
    }))
  }

  const handleSelectShieldGear = (gear: Exclude<ShieldGear, 'custom'>) => {
    const flags = applyShieldGearPreset(gear)
    patchStudioStore({
      ...flags,
      activeSlot: 'gear',
    })
  }

  const applyImportedNodes = (
    importedNodes: OmniNode[],
    format: string | null,
    meta: typeof studio.subMeta,
    extraPatch?: Partial<typeof studio>,
  ): number => {
    const { cleanNodes: validClean } = partitionSubscriptionNodes(importedNodes)
    const preservedHops = studio.selectedHops
      .map((prevId) => {
        const byId = validClean.find((n) => n.id === prevId)
        if (byId) return byId.id
        const prevNode = studio.nodes.find((n) => n.id === prevId)
        if (!prevNode) return null
        return validClean.find((n) => n.name === prevNode.name)?.id ?? null
      })
      .filter((id): id is string => Boolean(id))

    patchStudioStore({
      ...extraPatch,
      profileName:
        extraPatch?.profileName ??
        meta?.title?.trim() ??
        studio.profileName,
      nodes: importedNodes,
      subMeta: meta,
      detectedFormat: format,
      selectedHops:
        preservedHops.length > 0
          ? preservedHops
          : validClean[0]
            ? [validClean[0].id]
            : [],
    })
    setRegionFilter('ALL')
    return validClean.length
  }

  const handleClipboardImport = async () => {
    setErrorMessage(null)
    setStatusMessage(null)
    try {
      const clip = await navigator.clipboard.readText()
      if (!clip.trim()) {
        setErrorMessage('剪贴板为空，请先复制订阅链接、节点分享链或 YAML 文本')
        return
      }
      const target = extractDeepLinkTarget(clip)
      if (target.kind === 'remote') {
        const res = await omniImportRemoteUrl(target.value, true)
        const count = applyImportedNodes(
          res.nodes,
          res.format ?? 'clash-yaml',
          res.metadata,
          { remoteUrl: target.value },
        )
        setStatusMessage(`已从剪贴板识别远程订阅并装填 ${count} 个可用节点`)
      } else {
        const res = await omniImportUniversal(target.value)
        const count = applyImportedNodes(
          res.nodes,
          res.format ?? 'uri-list',
          null,
          { rawInput: target.value },
        )
        setStatusMessage(`已从剪贴板解析并装填 ${count} 个可用节点`)
      }
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleSmartInputImport = async () => {
    setErrorMessage(null)
    setStatusMessage(null)
    const trimmed = studio.remoteUrl.trim()
    if (!trimmed) {
      setErrorMessage('请先粘贴机场订阅链接（https://...）或节点分享链')
      return
    }
    const target = extractDeepLinkTarget(trimmed)
    try {
      if (target.kind === 'remote') {
        const res = await omniImportRemoteUrl(target.value, true)
        const count = applyImportedNodes(
          res.nodes,
          res.format ?? 'clash-yaml',
          res.metadata,
        )
        setStatusMessage(`订阅导入完成：共 ${count} 个可用节点`)
      } else {
        const res = await omniImportUniversal(target.value)
        const count = applyImportedNodes(
          res.nodes,
          res.format ?? 'uri-list',
          null,
          { rawInput: target.value },
        )
        setStatusMessage(`已识别并装填 ${count} 个可用节点`)
      }
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleRawImport = async () => {
    setErrorMessage(null)
    setStatusMessage(null)
    try {
      const res = await omniImportUniversal(studio.rawInput)
      const count = applyImportedNodes(
        res.nodes,
        res.format ?? 'clash-yaml',
        null,
      )
      setShowRawPaste(false)
      setStatusMessage(
        `成功解析 ${count} 个可用节点（格式: ${res.format ?? 'clash-yaml'}）`,
      )
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleSyncFromProfiles = async () => {
    setErrorMessage(null)
    try {
      const trimmedRemote = studio.remoteUrl.trim()
      if (/^https:\/\//i.test(trimmedRemote)) {
        const res = await omniImportRemoteUrl(trimmedRemote, true)
        const count = applyImportedNodes(
          res.nodes,
          res.format ?? 'clash-yaml',
          res.metadata,
        )
        setStatusMessage(
          `已刷新远程订阅${res.metadata.title ? `「${res.metadata.title}」` : ''}：共 ${count} 个可用节点`,
        )
        return
      }
      const profs = await getProfiles()
      if (!profs.current) {
        setErrorMessage('暂无已保存的激活订阅，请直接粘贴订阅链接或从剪贴板导入')
        return
      }
      const activeItem = profs.items?.find((it) => it.uid === profs.current)
      const yamlText = await readProfileFile(profs.current)
      const parsed = await omniImportUniversal(yamlText)
      const count = applyImportedNodes(
        parsed.nodes,
        parsed.format ?? 'clash-yaml',
        studio.subMeta,
        { profileName: activeItem?.name ?? studio.profileName },
      )
      setStatusMessage(
        `已同步激活订阅「${activeItem?.name ?? '默认订阅'}」：共 ${count} 个可用节点`,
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
      const res = await omniImportUniversal(decoded)
      const count = applyImportedNodes(
        res.nodes,
        res.format ?? 'uri-list',
        null,
        { rawInput: decoded },
      )
      setStatusMessage(`已从离线二维码识别导入 ${count} 个可用节点`)
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleBatchPing = async (forceAllowInsecure?: boolean) => {
    if (cleanNodes.length === 0) return null
    const useInsecure = forceAllowInsecure ?? studio.allowInsecureTls
    setPingingNodes(true)
    setErrorMessage(null)
    try {
      const results = await omniBatchPing(cleanNodes, null, useInsecure)
      const next: Record<string, OmniNodeDelayResult> = {}
      for (const item of results) {
        next[item.nodeId] = item
      }
      patchStudioStore({ delayMap: next })
      setStatusMessage(`已完成 ${results.length} 个节点的无入站真连接并发测速`)
      return next
    } catch (err) {
      setErrorMessage(String(err))
      return null
    } finally {
      setPingingNodes(false)
    }
  }

  const handleEnableInsecureTlsAndReping = async () => {
    patchStudioStore({ allowInsecureTls: true })
    await handleBatchPing(true)
  }

  const handlePickFastestAuto = async (): Promise<string | null> => {
    setErrorMessage(null)
    if (cleanNodes.length === 0) {
      setErrorMessage('请先导入订阅或节点')
      return null
    }
    const existingBest = pickFastestHealthyNodeId(cleanNodes, studio.delayMap)
    if (existingBest) {
      patchStudioStore((prev) => ({
        selectedHops:
          prev.topology === 'chain'
            ? assignChainHopRole(prev.selectedHops, existingBest, 'relay')
            : [existingBest],
      }))
      const found = cleanNodes.find((n) => n.id === existingBest)
      setStatusMessage(
        `已自动装填最低延迟节点：${found?.name ?? existingBest} (${studio.delayMap[existingBest]?.delayMs} ms)`,
      )
      return existingBest
    }

    const freshDelayMap = await handleBatchPing()
    if (!freshDelayMap) return null
    const best = pickFastestHealthyNodeId(cleanNodes, freshDelayMap)
    if (best) {
      patchStudioStore((prev) => ({
        selectedHops:
          prev.topology === 'chain'
            ? assignChainHopRole(prev.selectedHops, best, 'relay')
            : [best],
      }))
      const found = cleanNodes.find((n) => n.id === best)
      setStatusMessage(
        `已完成测速并装填最快节点：${found?.name ?? best} (${freshDelayMap[best]?.delayMs} ms)`,
      )
      return best
    }
    setErrorMessage('测速已完成，暂未探测到健康的低延迟节点')
    return null
  }

  const handleSaveCurrentExit = async (silent = false) => {
    const cur = getStudioStore()
    if (!cur.exitHost.trim()) {
      if (!silent) {
        setErrorMessage('请先填写静态落地出口的服务器 IP 或域名后再保存')
      }
      return
    }
    try {
      const portNum = Number.parseInt(cur.exitPort, 10) || 1080
      const vault = await omniSaveExitProfile(
        {
          id: cur.activeSavedExitId ?? '',
          label: cur.exitLabel.trim() || `${cur.exitHost.trim()}:${portNum}`,
          host: cur.exitHost.trim(),
          port: portNum,
          username: cur.exitUsername,
          password: cur.exitPassword,
          expectedIpv4: cur.expectedIpv4.trim(),
        },
        true,
      )
      patchStudioStore({
        savedExits: vault.items,
        activeSavedExitId: vault.activeId ?? null,
      })
      if (!silent) {
        setStatusMessage(
          `落地出口已通过 DPAPI 硬件加密保存（共 ${vault.items.length} 条）`,
        )
      }
    } catch (err) {
      if (!silent) setErrorMessage(String(err))
    }
  }

  const handleSelectSavedExit = (item: OmniSavedExitProfile) => {
    patchStudioStore({
      activeSavedExitId: item.id,
      exitLabel: item.label,
      exitHost: item.host,
      exitPort: String(item.port),
      exitUsername: item.username,
      exitPassword: item.password,
      expectedIpv4:
        item.expectedIpv4 !== undefined
          ? item.expectedIpv4
          : studio.expectedIpv4,
    })
    setChainGuideMode('static_exit')
    void omniSaveExitProfile(item, true).catch(() => {})
    setStatusMessage(`已装填 #2 纯净落地：${item.label} (${item.host}:${item.port})`)
  }

  const handleDeleteSavedExitItem = async (id: string) => {
    try {
      const vault = await omniDeleteSavedExit(id)
      patchStudioStore({
        savedExits: vault.items,
        activeSavedExitId: vault.activeId ?? null,
      })
      setStatusMessage('已从 DPAPI 加密保险箱移除该落地出口')
    } catch (err) {
      setErrorMessage(String(err))
    }
  }

  const handleSmartParseExit = () => {
    const parsed = parseQuickExitLine(quickExitPaste)
    if (!parsed) {
      setErrorMessage(
        '未能识别格式，支持 ip:端口:账号:密码、账号:密码@ip:端口 或 socks5://...',
      )
      return
    }
    patchStudioStore({
      activeSavedExitId: null,
      exitLabel: parsed.label,
      exitHost: parsed.host,
      exitPort: parsed.port,
      exitUsername: parsed.username,
      exitPassword: parsed.password,
    })
    setQuickExitPaste('')
    void omniSaveExitProfile(
      {
        id: '',
        label: parsed.label,
        host: parsed.host,
        port: Number.parseInt(parsed.port, 10) || 1080,
        username: parsed.username,
        password: parsed.password,
        expectedIpv4: studio.expectedIpv4.trim(),
      },
      true,
    )
      .then((vault) => {
        patchStudioStore({
          savedExits: vault.items,
          activeSavedExitId: vault.activeId ?? null,
        })
        setStatusMessage(`已识别并加密保存落地出口：${parsed.host}:${parsed.port}`)
      })
      .catch((err) => setErrorMessage(String(err)))
  }

  const handleConnectSession = async (overrides?: ConnectOverrides) => {
    setErrorMessage(null)
    setStatusMessage(null)
    const cur = getStudioStore()
    const effTopology = overrides?.topology ?? cur.topology
    const effHopIds = overrides?.selectedHops ?? cur.selectedHops
    const effAllowInsecure =
      overrides?.allowInsecureTls ?? cur.allowInsecureTls

    const hopsToUse = effHopIds
      .map((id) => cleanNodes.find((n) => n.id === id))
      .filter((n): n is OmniNode => Boolean(n))

    if (hopsToUse.length === 0) {
      setErrorMessage('请先在节点矩阵中装填至少一个可用过墙节点')
      return
    }
    if (effTopology === 'chain' && cur.exitHost.trim()) {
      void handleSaveCurrentExit(true)
    }

    setConnectingSession(true)
    try {
      const next = await omniConnectSession({
        compile: {
          topology: effTopology,
          hops: hopsToUse,
          exit:
            effTopology === 'chain' && cur.exitHost.trim()
              ? {
                  host: cur.exitHost.trim(),
                  port: Number.parseInt(cur.exitPort, 10) || 1080,
                  username: cur.exitUsername,
                  password: cur.exitPassword,
                }
              : undefined,
          preset: cur.preset,
          enableUdp: cur.enableUdp,
          blockQuic: cur.blockQuic,
          allowInsecureTls: effAllowInsecure,
          antiDpi: {
            enableFragment: cur.enableFragment,
            fragmentPackets: cur.fragmentPackets,
            fragmentLength: cur.fragmentLength,
            fragmentDelay: cur.fragmentDelay,
            enableNoise: cur.enableNoise,
            enableMux: cur.enableMux,
          },
        },
        expectedIpv4: cur.expectedIpv4.trim() || null,
        enableSystemProxy: cur.enableSystemProxy,
        enableTunMode: cur.enableTunMode,
        skipOnlineProbe: false,
        mergeYaml: cur.mergeYaml.trim() || null,
        jsScript: cur.jsScript.trim() || null,
      })
      setSessionStatus(next)
      patchStudioStore({
        topology: effTopology,
        selectedHops: effHopIds,
        allowInsecureTls: effAllowInsecure,
        committedSession: captureSessionSnapshot({
          ...cur,
          topology: effTopology,
          selectedHops: effHopIds,
          allowInsecureTls: effAllowInsecure,
        }),
      })
      setStatusMessage(
        `光路已接通（${formatEngineModeLabel(next.engineMode)}${next.observedIpv4 ? ` · 出口 IPv4: ${next.observedIpv4}` : ''}）`,
      )
    } catch (err) {
      const snap = await sessionReads.readOmniSession().catch(() => null)
      if (snap) setSessionStatus(snap)
      if (snap?.errorCode === 'OMNI_CONNECTION_CANCELLED') {
        setStatusMessage(
          snap.phase === 'connected'
            ? '已取消本次切换，继续保持上一条稳定光路'
            : '已取消连接',
        )
      } else if (
        !effAllowInsecure &&
        hopsToUse.some((n) => n.declaredInsecureTls)
      ) {
        setErrorMessage(
          `当前节点声明了机场自签证书，请开启自签证书兼容后重连（底层详情：${errorDetail(err)}）`,
        )
      } else {
        setErrorMessage(errorDetail(err))
      }
    } finally {
      setConnectingSession(false)
      void omniWinDetectProxyConflicts()
        .then(setConflictReport)
        .catch(() => {})
    }
  }

  const handleRevertStaged = () => {
    const committed = studio.committedSession
    if (!committed) return
    patchStudioStore(captureSessionSnapshot(committed))
    setErrorMessage(null)
    setStatusMessage('已撤销暂存改动，恢复为当前在线光路配置')
  }

  const handleDisconnectSession = async () => {
    setErrorMessage(null)
    setDisconnectingSession(true)
    try {
      const snap = await omniDisconnectSession()
      setSessionStatus(snap)
      patchStudioStore({ committedSession: null })
      setStatusMessage('已安全断开双核光路并恢复系统原始网络')
    } catch (err) {
      setErrorMessage(errorDetail(err))
      const snap = await sessionReads.readOmniSession().catch(() => null)
      if (snap) setSessionStatus(snap)
    } finally {
      setDisconnectingSession(false)
      void omniWinDetectProxyConflicts()
        .then(setConflictReport)
        .catch(() => {})
    }
  }

  const handleCancelConnection = async () => {
    try {
      await omniCancelConnection()
      setStatusMessage('正在中止本次切换并回滚至原连接状态…')
    } catch (err) {
      setErrorMessage(errorDetail(err))
    }
  }

  const handleDoubleClickNode = (nodeId: string) => {
    const nextHops =
      studio.topology === 'chain'
        ? assignChainHopRole(studio.selectedHops, nodeId, 'relay')
        : [nodeId]
    patchStudioStore({ selectedHops: nextHops })
    void handleConnectSession({ selectedHops: nextHops })
  }

  const handleTriggerHopRemedy = async (kind: HopRemedyKind) => {
    if (kind === 'enable_insecure_tls') {
      patchStudioStore({ allowInsecureTls: true })
      await handleConnectSession({ allowInsecureTls: true })
      return
    }
    if (kind === 'pick_fastest_hop1') {
      const bestId = await handlePickFastestAuto()
      if (bestId) {
        const cur = getStudioStore()
        await handleConnectSession({ selectedHops: cur.selectedHops })
      }
      return
    }
    if (kind === 'focus_exit_vault') {
      patchStudioStore({ viewMode: 'workbench', activeSlot: 'hop2' })
      setShowManualExitForm(true)
      return
    }
    if (kind === 'switch_single_test') {
      const firstHop = studio.selectedHops.slice(0, 1)
      patchStudioStore({ topology: 'single', selectedHops: firstHop })
      await handleConnectSession({ topology: 'single', selectedHops: firstHop })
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

  const handleInstallTunService = async () => {
    setTunServiceBusy(true)
    setErrorMessage(null)
    try {
      const next = await omniWinInstallTunService()
      setTunServiceStatus(next)
      if (next.installed && next.running) {
        setStatusMessage(
          '免管理员 TUN 后台服务已安装并就绪，现在可以直接以普通权限开启 TUN',
        )
        const updatedConflicts = await omniWinDetectProxyConflicts().catch(
          () => null,
        )
        if (updatedConflicts) setConflictReport(updatedConflicts)
      } else {
        setErrorMessage(
          next.detail ?? '后台服务尚未进入运行状态，请前往双核工程室查看详情或重试',
        )
      }
    } catch (err) {
      setErrorMessage(errorDetail(err))
    } finally {
      setTunServiceBusy(false)
    }
  }

  const handleRefreshConflicts = async () => {
    setErrorMessage(null)
    try {
      const next = await omniWinDetectProxyConflicts()
      setConflictReport(next)
      if (!next.hasConflict) {
        setStatusMessage('未检测到外部代理进程、服务或系统代理冲突')
      }
    } catch (err) {
      setErrorMessage(errorDetail(err))
    }
  }

  const handleTakeoverProxyConflicts = async () => {
    setTakingOverConflicts(true)
    setErrorMessage(null)
    try {
      const res = await omniWinTakeoverProxyConflicts()
      const [nextConflicts, nextSvc] = await Promise.all([
        omniWinDetectProxyConflicts().catch(() => null),
        omniWinGetTunServiceStatus().catch(() => null),
      ])
      if (nextConflicts) setConflictReport(nextConflicts)
      if (nextSvc) setTunServiceStatus(nextSvc)
      if (res.remainingConflicts.length > 0 || res.needsServiceUpgrade) {
        setErrorMessage(
          `${res.message}${res.remainingConflicts.length > 0 ? `；仍存在：${res.remainingConflicts.join('、')}` : ''}`,
        )
      } else {
        setStatusMessage(res.message)
      }
    } catch (err) {
      setErrorMessage(errorDetail(err))
    } finally {
      setTakingOverConflicts(false)
    }
  }

  return (
    <BasePage
      title="光学链路台"
      header={
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <Chip
            size="small"
            color={
              isConnected ? 'success' : isBusySession ? 'warning' : 'default'
            }
            variant={isConnected ? 'filled' : 'outlined'}
            className="omni-mono"
            label={
              isConnected
                ? `ACTIVE${sessionStatus.observedIpv4 ? ` · ${sessionStatus.observedIpv4}` : ''}`
                : isBusySession
                  ? 'CONNECTING'
                  : 'STANDBY'
            }
          />
          {studio.auditReport && (
            <Chip
              size="small"
              variant="outlined"
              color={
                studio.auditReport.rating === 'low_risk'
                  ? 'success'
                  : studio.auditReport.rating === 'medium_risk'
                    ? 'warning'
                    : 'error'
              }
              className="omni-mono"
              label={`SHIELD ${studio.auditReport.score}`}
              onClick={() => void navigate('/shield')}
              clickable
            />
          )}
        </Stack>
      }
    >
      <Stack spacing={2} sx={{ pb: 4 }}>
        <RelayTopologyBar
          sessionStatus={sessionStatus}
          isConnected={isConnected}
          isBusySession={isBusySession}
          connectingSession={connectingSession}
          pingingNodes={pingingNodes}
          nodesCount={cleanNodes.length}
          selectedHopNodes={selectedHopNodes}
          liveHopName={liveHopName}
          delayMap={studio.delayMap}
          topology={studio.topology}
          preset={studio.preset}
          viewMode={studio.viewMode}
          activeSlot={studio.activeSlot}
          shieldGear={shieldGear}
          stagedDiff={stagedDiff}
          hopFault={hopFault}
          exitHost={studio.exitHost}
          exitPort={studio.exitPort}
          exitLabel={studio.exitLabel}
          auditReport={studio.auditReport}
          onViewModeChange={(next) => patchStudioStore({ viewMode: next })}
          onFocusSlot={(slot) => {
            patchStudioStore({ activeSlot: slot, viewMode: 'workbench' })
          }}
          onTopologyChange={handleTopologySwitch}
          onPresetChange={(next) => patchStudioStore({ preset: next })}
          onRemoveHop={(nodeId) =>
            patchStudioStore((prev) => ({
              selectedHops: prev.selectedHops.filter((id) => id !== nodeId),
            }))
          }
          onNavigateShield={() => void navigate('/shield')}
          onPickFastestAuto={() => void handlePickFastestAuto()}
          onConnectSession={() => void handleConnectSession()}
          onRevertStaged={handleRevertStaged}
          onDisconnectSession={() => void handleDisconnectSession()}
          onCancelConnection={() => void handleCancelConnection()}
          onTriggerHopRemedy={(kind) => void handleTriggerHopRemedy(kind)}
        />

        {conflictReport?.hasConflict && (
          <Alert
            severity="warning"
            action={
              <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                <Button
                  color="inherit"
                  size="small"
                  variant="outlined"
                  disabled={takingOverConflicts}
                  onClick={() => void handleTakeoverProxyConflicts()}
                >
                  {takingOverConflicts ? '接管中...' : '一键关闭冲突代理并接管'}
                </Button>
                {conflictReport.needsServiceUpgrade && (
                  <Button
                    color="inherit"
                    size="small"
                    disabled={tunServiceBusy}
                    onClick={() => void handleInstallTunService()}
                  >
                    {tunServiceBusy ? '升级中...' : '升级后台服务'}
                  </Button>
                )}
                <Button
                  color="inherit"
                  size="small"
                  disabled={takingOverConflicts}
                  onClick={() => void handleRefreshConflicts()}
                >
                  重新检测
                </Button>
              </Stack>
            }
          >
            {`检测到外部代理冲突：${formatConflictBannerDetail(conflictReport)}`}
          </Alert>
        )}

        {(sessionStatus.detail || sessionStatus.tunFallbackReason) && (
          <Alert
            severity={
              sessionStatus.phase === 'recovery_required' ? 'error' : 'info'
            }
            action={
              sessionStatus.tunFallbackReason?.includes('ELEVATION_REQUIRED') &&
              !tunServiceStatus?.tunReady ? (
                <Button
                  color="inherit"
                  size="small"
                  disabled={tunServiceBusy}
                  onClick={() => void handleInstallTunService()}
                >
                  {tunServiceBusy ? '授权安装中...' : '一键安装免管理员服务'}
                </Button>
              ) : undefined
            }
          >
            {sessionStatus.detail ??
              formatTunFallbackNotice(sessionStatus.tunFallbackReason)}
          </Alert>
        )}
        {statusMessage && (
          <Alert severity="success" onClose={() => setStatusMessage(null)}>
            {statusMessage}
          </Alert>
        )}
        {errorMessage && !hopFault && (
          <Alert severity="error" onClose={() => setErrorMessage(null)}>
            {errorMessage}
          </Alert>
        )}

        {/* Zen Mode (随行极简舱) vs. Workbench Mode (完整工作台) */}
        {studio.viewMode === 'zen' ? (
          <Paper
            elevation={0}
            sx={{
              p: 2.25,
              borderRadius: 3,
              border: '1px solid',
              borderColor: 'divider',
              bgcolor: alpha(
                theme.palette.background.paper,
                isDark ? 0.88 : 0.96,
              ),
            }}
          >
            <Stack spacing={2}>
              {/* Zen Source & Quick Actions Header */}
              <Stack
                direction={{ xs: 'column', sm: 'row' }}
                spacing={1}
                sx={{
                  justifyContent: 'space-between',
                  alignItems: { xs: 'stretch', sm: 'center' },
                }}
              >
                <Stack
                  direction="row"
                  spacing={0.85}
                  sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.5 }}
                >
                  <Typography variant="subtitle2" sx={{ fontWeight: 700 }}>
                    随行快捷切线舱
                  </Typography>
                  <Chip
                    size="small"
                    variant="outlined"
                    label={`${studio.profileName.trim() || '当前订阅'} · ${cleanNodes.length} 节点`}
                    sx={{ height: 21, fontSize: 11 }}
                  />
                  {quotaInfo && (
                    <Chip
                      size="small"
                      color="info"
                      variant="outlined"
                      className="omni-mono"
                      label={`${quotaInfo.usedGb}/${quotaInfo.totalGb} GB`}
                      sx={{ height: 21, fontSize: 10.5 }}
                    />
                  )}
                </Stack>

                <Stack
                  direction="row"
                  spacing={0.75}
                  sx={{ alignItems: 'center', flexWrap: 'wrap' }}
                >
                  <Button
                    size="small"
                    variant="outlined"
                    disabled={pingingNodes || cleanNodes.length === 0}
                    startIcon={<SpeedRoundedIcon fontSize="small" />}
                    onClick={() => void handleBatchPing()}
                  >
                    {pingingNodes ? '测速中...' : '一键测速'}
                  </Button>
                  <Button
                    size="small"
                    variant="outlined"
                    color="primary"
                    disabled={pingingNodes || cleanNodes.length === 0}
                    startIcon={<AutoFixHighRoundedIcon fontSize="small" />}
                    onClick={() => void handlePickFastestAuto()}
                  >
                    选最快
                  </Button>
                  <Button
                    size="small"
                    variant="text"
                    startIcon={<GridViewRoundedIcon fontSize="small" />}
                    onClick={() => patchStudioStore({ viewMode: 'workbench' })}
                  >
                    展开完整工作台
                  </Button>
                </Stack>
              </Stack>

              {/* Zen Quick Hop-1 Pills */}
              {cleanNodes.length === 0 ? (
                <Stack
                  direction={{ xs: 'column', sm: 'row' }}
                  spacing={1.25}
                  sx={{
                    p: 2,
                    borderRadius: 2,
                    border: '1px dashed',
                    borderColor: 'divider',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                  }}
                >
                  <Typography variant="body2" color="text.secondary">
                    尚未装填订阅节点，可从剪贴板一键导入或读取已保存订阅。
                  </Typography>
                  <Stack direction="row" spacing={1}>
                    <Button
                      size="small"
                      variant="contained"
                      disableElevation
                      startIcon={<ContentPasteGoRoundedIcon />}
                      onClick={() => void handleClipboardImport()}
                    >
                      剪贴板导入
                    </Button>
                    <Button
                      size="small"
                      variant="outlined"
                      startIcon={<SyncRoundedIcon />}
                      onClick={() => void handleSyncFromProfiles()}
                    >
                      读取订阅
                    </Button>
                  </Stack>
                </Stack>
              ) : (
                <Box>
                  <Typography
                    variant="caption"
                    color="text.secondary"
                    sx={{ display: 'block', mb: 0.85 }}
                  >
                    #1 优选过墙节点（单击装填，双击直接接通）
                  </Typography>
                  <Box
                    sx={{
                      display: 'grid',
                      gridTemplateColumns: {
                        xs: '1fr',
                        sm: 'repeat(2, minmax(0, 1fr))',
                        lg: 'repeat(5, minmax(0, 1fr))',
                      },
                      gap: 0.85,
                    }}
                  >
                    {zenQuickNodes.map((node) => {
                      const active = studio.selectedHops[0] === node.id
                      const reg = detectNodeRegion(node.name)
                      const delay = studio.delayMap[node.id]
                      return (
                        <Box
                          key={node.id}
                          onClick={() =>
                            patchStudioStore((prev) => ({
                              selectedHops:
                                prev.topology === 'chain'
                                  ? assignChainHopRole(
                                      prev.selectedHops,
                                      node.id,
                                      'relay',
                                    )
                                  : [node.id],
                            }))
                          }
                          onDoubleClick={() => handleDoubleClickNode(node.id)}
                          sx={{
                            px: 1.25,
                            py: 1,
                            borderRadius: 2,
                            cursor: 'pointer',
                            userSelect: 'none',
                            border: '1px solid',
                            borderColor: active
                              ? theme.palette.primary.main
                              : 'divider',
                            bgcolor: active
                              ? alpha(
                                  theme.palette.primary.main,
                                  isDark ? 0.14 : 0.08,
                                )
                              : alpha(
                                  theme.palette.background.default,
                                  isDark ? 0.45 : 0.65,
                                ),
                            '&:hover': {
                              borderColor: theme.palette.primary.main,
                            },
                          }}
                        >
                          <Stack
                            direction="row"
                            spacing={0.5}
                            sx={{
                              justifyContent: 'space-between',
                              alignItems: 'center',
                            }}
                          >
                            <Typography
                              variant="caption"
                              noWrap
                              sx={{ fontWeight: active ? 700 : 600 }}
                            >
                              {reg.flag} {node.name}
                            </Typography>
                          </Stack>
                          <Typography
                            variant="caption"
                            className="omni-mono"
                            color={
                              delay?.healthy && delay.delayMs > 0
                                ? 'success.main'
                                : 'text.secondary'
                            }
                            sx={{ fontSize: 10.5 }}
                          >
                            {delay?.healthy && delay.delayMs > 0
                              ? `${delay.delayMs} ms`
                              : node.protocol.toUpperCase()}
                          </Typography>
                        </Box>
                      )
                    })}
                  </Box>
                </Box>
              )}

              {/* Zen Chain Exit Vault Quick Switcher (Only in Chain Mode) */}
              {studio.topology === 'chain' && (
                <Box
                  sx={{
                    p: 1.35,
                    borderRadius: 2,
                    border: '1px solid',
                    borderColor: alpha(theme.palette.warning.main, 0.38),
                    bgcolor: alpha(
                      theme.palette.warning.main,
                      isDark ? 0.06 : 0.03,
                    ),
                  }}
                >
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
                      spacing={0.75}
                      sx={{
                        alignItems: 'center',
                        flexWrap: 'wrap',
                        rowGap: 0.5,
                      }}
                    >
                      <PublicRoundedIcon color="warning" fontSize="small" />
                      <Typography variant="caption" sx={{ fontWeight: 700 }}>
                        #2 住宅落地保险箱：
                      </Typography>
                      {studio.savedExits.length === 0 ? (
                        <Typography variant="caption" color="text.secondary">
                          尚未保存静态住宅 SOCKS5 出口
                        </Typography>
                      ) : (
                        studio.savedExits.map((item) => (
                          <Chip
                            key={item.id}
                            size="small"
                            clickable
                            color={
                              studio.activeSavedExitId === item.id
                                ? 'warning'
                                : 'default'
                            }
                            variant={
                              studio.activeSavedExitId === item.id
                                ? 'filled'
                                : 'outlined'
                            }
                            label={item.label}
                            onClick={() => handleSelectSavedExit(item)}
                          />
                        ))
                      )}
                    </Stack>
                    <Button
                      size="small"
                      color="warning"
                      variant="text"
                      onClick={() =>
                        patchStudioStore({
                          viewMode: 'workbench',
                          activeSlot: 'hop2',
                        })
                      }
                      sx={{ fontSize: 12 }}
                    >
                      配置落地出口 →
                    </Button>
                  </Stack>
                </Box>
              )}

              {/* Zen 3-Gear Quick Bar */}
              <Stack
                direction="row"
                spacing={0.85}
                sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.65 }}
              >
                <Typography variant="caption" color="text.secondary">
                  护盾档位：
                </Typography>
                <Chip
                  size="small"
                  clickable
                  icon={<BoltRoundedIcon fontSize="small" />}
                  color={shieldGear === 'speed' ? 'primary' : 'default'}
                  variant={shieldGear === 'speed' ? 'filled' : 'outlined'}
                  label="日常高速档"
                  onClick={() => handleSelectShieldGear('speed')}
                />
                <Chip
                  size="small"
                  clickable
                  icon={<ShieldRoundedIcon fontSize="small" />}
                  color={shieldGear === 'stealth' ? 'primary' : 'default'}
                  variant={shieldGear === 'stealth' ? 'filled' : 'outlined'}
                  label="AI 纯净风控档"
                  onClick={() => handleSelectShieldGear('stealth')}
                />
                <Chip
                  size="small"
                  clickable
                  icon={<WifiTetheringRoundedIcon fontSize="small" />}
                  color={shieldGear === 'tun' ? 'primary' : 'default'}
                  variant={shieldGear === 'tun' ? 'filled' : 'outlined'}
                  label="全机虚拟网卡档"
                  onClick={() => handleSelectShieldGear('tun')}
                />
              </Stack>
            </Stack>
          </Paper>
        ) : (
          <Box
            sx={{
              display: 'grid',
              gridTemplateColumns: {
                xs: '1fr',
                lg: 'minmax(0, 1.62fr) minmax(335px, 1fr)',
              },
              gap: 2,
              alignItems: 'start',
            }}
          >
            <NodeMatrixPanel
              profileName={studio.profileName}
              remoteUrl={studio.remoteUrl}
              rawInput={studio.rawInput}
              detectedFormat={studio.detectedFormat}
              showRawPaste={showRawPaste}
              quotaInfo={quotaInfo}
              updateIntervalHours={studio.subMeta?.updateIntervalHours}
              nodes={studio.nodes}
              cleanNodes={cleanNodes}
              incompatibleNodes={incompatibleNodes}
              infoAnnouncements={infoAnnouncements}
              displayedNodes={displayedNodes}
              selectedHops={studio.selectedHops}
              topology={studio.topology}
              activeSlot={studio.activeSlot}
              regionFilter={regionFilter}
              nodeFilter={nodeFilter}
              nodeScope={nodeScope}
              sortByDelay={studio.sortByDelay}
              pingingNodes={pingingNodes}
              allowInsecureTls={studio.allowInsecureTls}
              delayMap={studio.delayMap}
              onRemoteUrlChange={(val) => patchStudioStore({ remoteUrl: val })}
              onRawInputChange={(val) => patchStudioStore({ rawInput: val })}
              onToggleRawPaste={() => setShowRawPaste((v) => !v)}
              onSmartInputImport={() => void handleSmartInputImport()}
              onClipboardImport={() => void handleClipboardImport()}
              onRawImport={() => void handleRawImport()}
              onClearRaw={() => patchStudioStore({ rawInput: '' })}
              onQrFileSelected={(f) => void handleQrFileSelected(f)}
              onSyncFromProfiles={() => void handleSyncFromProfiles()}
              onRegionFilterChange={setRegionFilter}
              onNodeFilterChange={setNodeFilter}
              onNodeScopeChange={setNodeScope}
              onSortByDelayChange={(checked) =>
                patchStudioStore({ sortByDelay: checked })
              }
              onBatchPing={() => void handleBatchPing()}
              onPickFastestAuto={() => void handlePickFastestAuto()}
              onEnableInsecureTlsAndReping={() =>
                void handleEnableInsecureTlsAndReping()
              }
              onSelectNode={(nodeId) =>
                patchStudioStore((prev) => ({
                  activeSlot: 'hop1',
                  selectedHops: selectNodeForTopology(
                    prev.selectedHops,
                    nodeId,
                    prev.topology,
                  ),
                }))
              }
              onDoubleClickNode={handleDoubleClickNode}
              onAssignChainRole={(nodeId, role) =>
                patchStudioStore((prev) => ({
                  selectedHops: assignChainHopRole(
                    prev.selectedHops,
                    nodeId,
                    role,
                  ),
                }))
              }
              onShareQr={(node) => void handleShareQr(node)}
            />

            <InspectorPanel
              activeSlot={studio.activeSlot}
              topology={studio.topology}
              shieldGear={shieldGear}
              chainGuideMode={chainGuideMode}
              onChainGuideModeChange={setChainGuideMode}
              onSelectShieldGear={handleSelectShieldGear}
              savedExits={studio.savedExits}
              activeSavedExitId={studio.activeSavedExitId}
              quickExitPaste={quickExitPaste}
              showManualExitForm={showManualExitForm}
              exitLabel={studio.exitLabel}
              exitHost={studio.exitHost}
              exitPort={studio.exitPort}
              exitUsername={studio.exitUsername}
              exitPassword={studio.exitPassword}
              expectedIpv4={studio.expectedIpv4}
              onQuickExitPasteChange={setQuickExitPaste}
              onSmartParseExit={handleSmartParseExit}
              onToggleManualExitForm={() =>
                setShowManualExitForm((prev) => !prev)
              }
              onExitLabelChange={(v) => patchStudioStore({ exitLabel: v })}
              onExitHostChange={(v) => patchStudioStore({ exitHost: v })}
              onExitPortChange={(v) => patchStudioStore({ exitPort: v })}
              onExitUsernameChange={(v) =>
                patchStudioStore({ exitUsername: v })
              }
              onExitPasswordChange={(v) =>
                patchStudioStore({ exitPassword: v })
              }
              onExpectedIpv4Change={(v) =>
                patchStudioStore({ expectedIpv4: v })
              }
              onSelectSavedExit={handleSelectSavedExit}
              onDeleteSavedExit={(id) => void handleDeleteSavedExitItem(id)}
              onSaveCurrentExit={() => void handleSaveCurrentExit(false)}
              onClearExitForm={() =>
                patchStudioStore({
                  activeSavedExitId: null,
                  exitLabel: '',
                  exitHost: '',
                  exitPort: '1080',
                  exitUsername: '',
                  exitPassword: '',
                })
              }
              enableSystemProxy={studio.enableSystemProxy}
              enableTunMode={studio.enableTunMode}
              enableUdp={studio.enableUdp}
              blockQuic={studio.blockQuic}
              enableFragment={studio.enableFragment}
              allowInsecureTls={studio.allowInsecureTls}
              onToggleSystemProxy={(checked) =>
                patchStudioStore({ enableSystemProxy: checked })
              }
              onToggleTunMode={(checked) =>
                patchStudioStore({ enableTunMode: checked })
              }
              onToggleUdp={(checked) =>
                patchStudioStore({ enableUdp: checked })
              }
              onToggleBlockQuic={(checked) =>
                patchStudioStore({ blockQuic: checked })
              }
              onToggleFragment={(checked) =>
                patchStudioStore({ enableFragment: checked })
              }
              onToggleAllowInsecureTls={(checked) =>
                patchStudioStore({ allowInsecureTls: checked })
              }
              onNavigateShield={() => void navigate('/shield')}
              onNavigateLab={() => void navigate('/lab')}
              tunServiceStatus={tunServiceStatus}
              tunServiceBusy={tunServiceBusy}
              onInstallTunService={() => void handleInstallTunService()}
            />
          </Box>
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
