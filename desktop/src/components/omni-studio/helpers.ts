import type {
  OmniNode,
  OmniNodeDelayResult,
  OmniProxyConflictReport,
  OmniSubscriptionMetadata,
} from '@/services/bindings'

export type StudioSection = 'nodes' | 'unlock_sync' | 'advanced'
export type InspectorTab = 'exit_shield' | 'audit_unlock' | 'engine_sync'
export type QuickNodeScope = 'all' | 'fast' | 'xray' | 'selected'
export type OpticalSlotKey = 'gear' | 'hop1' | 'hop2'
export type ShieldGear = 'speed' | 'stealth' | 'tun' | 'custom'
export type NodeRegionCode =
  | 'ALL'
  | 'HK'
  | 'JP'
  | 'SG'
  | 'TW'
  | 'US'
  | 'KR'
  | 'EU'
  | 'OTHER'

export interface ShieldGearFlags {
  enableSystemProxy: boolean
  enableTunMode: boolean
  preset: 'allProxy' | 'chinaDirect'
  enableUdp: boolean
  blockQuic: boolean
}

export interface CommittedSessionSnapshot {
  topology: 'single' | 'chain'
  selectedHops: string[]
  exitHost: string
  exitPort: string
  exitUsername: string
  exitPassword: string
  expectedIpv4: string
  preset: 'allProxy' | 'chinaDirect'
  enableSystemProxy: boolean
  enableTunMode: boolean
  enableUdp: boolean
  blockQuic: boolean
  allowInsecureTls: boolean
  enableFragment: boolean
  fragmentPackets: string
  fragmentLength: string
  fragmentDelay: string
  enableNoise: boolean
  enableMux: boolean
  mergeYaml: string
  jsScript: string
}

export function captureSessionSnapshot(
  source: CommittedSessionSnapshot,
): CommittedSessionSnapshot {
  // 捕获和撤销共用完整字段表；凭证只留在会话内存中，不交给偏好持久化。
  return {
    topology: source.topology,
    selectedHops: [...source.selectedHops],
    exitHost: source.exitHost,
    exitPort: source.exitPort,
    exitUsername: source.exitUsername,
    exitPassword: source.exitPassword,
    expectedIpv4: source.expectedIpv4,
    preset: source.preset,
    enableSystemProxy: source.enableSystemProxy,
    enableTunMode: source.enableTunMode,
    enableUdp: source.enableUdp,
    blockQuic: source.blockQuic,
    allowInsecureTls: source.allowInsecureTls,
    enableFragment: source.enableFragment,
    fragmentPackets: source.fragmentPackets,
    fragmentLength: source.fragmentLength,
    fragmentDelay: source.fragmentDelay,
    enableNoise: source.enableNoise,
    enableMux: source.enableMux,
    mergeYaml: source.mergeYaml,
    jsScript: source.jsScript,
  }
}

export interface StagedSessionDiff {
  hasStagedChanges: boolean
  changedSlots: OpticalSlotKey[]
  summaryLabel: string
}

export type HopRemedyKind =
  | 'enable_insecure_tls'
  | 'pick_fastest_hop1'
  | 'focus_exit_vault'
  | 'switch_single_test'

export interface HopFaultDiagnosis {
  slot: OpticalSlotKey
  shortTitle: string
  detail: string
  remedyKind: HopRemedyKind | null
  remedyLabel: string | null
}

const INFO_NODE_NAME_RE =
  /剩余流量|套餐到期|到期时间|过期时间|距离下次重置|流量重置|建议.*更新.*订阅|请更新订阅|官网|备用网址|最新网址|防失联|群组|频道/i

export function isInfoAnnouncementNode(node: OmniNode): boolean {
  const host = node.server.trim().toLowerCase()
  if (
    host === '127.0.0.1' ||
    host === '0.0.0.0' ||
    host === 'localhost' ||
    host === '::1'
  ) {
    return true
  }
  return INFO_NODE_NAME_RE.test(node.name)
}

export function partitionSubscriptionNodes(nodes: OmniNode[]): {
  cleanNodes: OmniNode[]
  incompatibleNodes: OmniNode[]
  infoAnnouncements: string[]
} {
  const cleanNodes: OmniNode[] = []
  const incompatibleNodes: OmniNode[] = []
  const infoAnnouncements: string[] = []

  for (const node of nodes) {
    if (isInfoAnnouncementNode(node)) {
      const trimmed = node.name.trim()
      if (trimmed && !infoAnnouncements.includes(trimmed)) {
        infoAnnouncements.push(trimmed)
      }
      continue
    }
    if (node.rejection) {
      incompatibleNodes.push(node)
      continue
    }
    cleanNodes.push(node)
  }

  return { cleanNodes, incompatibleNodes, infoAnnouncements }
}

const REGION_RULES: readonly {
  code: Exclude<NodeRegionCode, 'ALL' | 'OTHER'>
  label: string
  flag: string
  pattern: RegExp
}[] = [
  {
    code: 'HK',
    label: '香港',
    flag: '🇭🇰',
    pattern: /香港|(?:\b|_)hk(?:\b|_|\d)|hong\s*kong/i,
  },
  {
    code: 'JP',
    label: '日本',
    flag: '🇯🇵',
    pattern: /日本|东京|大阪|(?:\b|_)jp(?:\b|_|\d)|japan|tokyo|osaka/i,
  },
  {
    code: 'SG',
    label: '新加坡',
    flag: '🇸🇬',
    pattern: /新加坡|狮城|(?:\b|_)sg(?:\b|_|\d)|singapore/i,
  },
  {
    code: 'TW',
    label: '台湾',
    flag: '🇹🇼',
    pattern: /台湾|台北|新北|彰化|(?:\b|_)tw(?:\b|_|\d)|taiwan|taipei/i,
  },
  {
    code: 'US',
    label: '美国',
    flag: '🇺🇸',
    pattern:
      /美国|洛杉矶|凤凰城|圣何塞|硅谷|西雅图|纽约|达拉斯|芝加哥|(?:\b|_)us(?:\b|_|\d)|united\s*states|america|los\s*angeles|phoenix|seattle/i,
  },
  {
    code: 'KR',
    label: '韩国',
    flag: '🇰🇷',
    pattern: /韩国|首尔|(?:\b|_)kr(?:\b|_|\d)|korea|seoul/i,
  },
  {
    code: 'EU',
    label: '欧美其他',
    flag: '🇪🇺',
    pattern:
      /英国|伦敦|德国|法兰克福|法国|巴黎|荷兰|阿姆斯特丹|欧洲|加拿大|多伦多|温哥华|(?:\b|_)(?:uk|de|fr|nl|ca)(?:\b|_|\d)|london|frankfurt|germany|france|canada/i,
  },
]

export function detectNodeRegion(name: string): {
  code: Exclude<NodeRegionCode, 'ALL'>
  label: string
  flag: string
} {
  for (const rule of REGION_RULES) {
    if (rule.pattern.test(name)) {
      return { code: rule.code, label: rule.label, flag: rule.flag }
    }
  }
  return { code: 'OTHER', label: '其他', flag: '🌐' }
}

export function groupAvailableRegions(nodes: OmniNode[]): Array<{
  code: NodeRegionCode
  label: string
  flag: string
  count: number
}> {
  const counts = new Map<Exclude<NodeRegionCode, 'ALL'>, number>()
  for (const node of nodes) {
    const reg = detectNodeRegion(node.name)
    counts.set(reg.code, (counts.get(reg.code) ?? 0) + 1)
  }

  const pills: Array<{
    code: NodeRegionCode
    label: string
    flag: string
    count: number
  }> = [{ code: 'ALL', label: '全部', flag: '✦', count: nodes.length }]

  for (const rule of REGION_RULES) {
    const c = counts.get(rule.code) ?? 0
    if (c > 0) {
      pills.push({
        code: rule.code,
        label: rule.label,
        flag: rule.flag,
        count: c,
      })
    }
  }
  const otherCount = counts.get('OTHER') ?? 0
  if (otherCount > 0) {
    pills.push({
      code: 'OTHER',
      label: '其他',
      flag: '🌐',
      count: otherCount,
    })
  }
  return pills
}

export function applyShieldGearPreset(
  gear: Exclude<ShieldGear, 'custom'>,
): ShieldGearFlags {
  switch (gear) {
    case 'speed':
      return {
        enableSystemProxy: true,
        enableTunMode: false,
        preset: 'chinaDirect',
        enableUdp: true,
        blockQuic: false,
      }
    case 'stealth':
      return {
        enableSystemProxy: true,
        enableTunMode: false,
        preset: 'chinaDirect',
        enableUdp: false,
        blockQuic: true,
      }
    case 'tun':
      return {
        enableSystemProxy: false,
        enableTunMode: true,
        preset: 'chinaDirect',
        enableUdp: false,
        blockQuic: true,
      }
  }
}

export function deriveShieldGear(flags: {
  enableSystemProxy: boolean
  enableTunMode: boolean
  enableUdp: boolean
  blockQuic: boolean
}): ShieldGear {
  if (flags.enableTunMode) {
    return 'tun'
  }
  if (flags.enableSystemProxy && flags.blockQuic && !flags.enableUdp) {
    return 'stealth'
  }
  if (flags.enableSystemProxy && flags.enableUdp && !flags.blockQuic) {
    return 'speed'
  }
  return 'custom'
}

export function formatShieldGearMeta(gear: ShieldGear): {
  title: string
  subtitle: string
} {
  switch (gear) {
    case 'speed':
      return {
        title: '日常高速档',
        subtitle: '系统代理 · 国内直连 · 允许 UDP',
      }
    case 'stealth':
      return {
        title: 'AI 纯净风控档',
        subtitle: '阻断 QUIC/853 · 禁 UDP 防侧漏',
      }
    case 'tun':
      return {
        title: '全机虚拟网卡档',
        subtitle: 'Wintun L3/L4 · Fake-IP · 进程豁免',
      }
    case 'custom':
      return {
        title: '自定义护盾组合',
        subtitle: '已按微调开关定制接管策略',
      }
  }
}

export function computeStagedSessionDiff(
  isConnected: boolean,
  committed: CommittedSessionSnapshot | null,
  draft: CommittedSessionSnapshot,
  firstHopName?: string,
): StagedSessionDiff {
  if (!isConnected || !committed) {
    return { hasStagedChanges: false, changedSlots: [], summaryLabel: '' }
  }

  const changedSlots: OpticalSlotKey[] = []

  const gearChanged =
    committed.preset !== draft.preset ||
    committed.enableSystemProxy !== draft.enableSystemProxy ||
    committed.enableTunMode !== draft.enableTunMode ||
    committed.enableUdp !== draft.enableUdp ||
    committed.blockQuic !== draft.blockQuic ||
    committed.allowInsecureTls !== draft.allowInsecureTls ||
    committed.enableFragment !== draft.enableFragment ||
    committed.fragmentPackets !== draft.fragmentPackets ||
    committed.fragmentLength !== draft.fragmentLength ||
    committed.fragmentDelay !== draft.fragmentDelay ||
    committed.enableNoise !== draft.enableNoise ||
    committed.enableMux !== draft.enableMux ||
    committed.expectedIpv4.trim() !== draft.expectedIpv4.trim() ||
    committed.mergeYaml !== draft.mergeYaml ||
    committed.jsScript !== draft.jsScript
  if (gearChanged) {
    changedSlots.push('gear')
  }

  const hop1Changed =
    (committed.selectedHops[0] ?? '') !== (draft.selectedHops[0] ?? '')
  if (hop1Changed) {
    changedSlots.push('hop1')
  }

  const exitChanged =
    committed.topology !== draft.topology ||
    (draft.topology === 'chain' &&
      (committed.exitHost.trim() !== draft.exitHost.trim() ||
        committed.exitPort.trim() !== draft.exitPort.trim() ||
        committed.exitUsername !== draft.exitUsername ||
        committed.exitPassword !== draft.exitPassword ||
        committed.selectedHops.slice(1).join(',') !==
          draft.selectedHops.slice(1).join(',')))
  if (exitChanged) {
    changedSlots.push('hop2')
  }

  if (changedSlots.length === 0) {
    return { hasStagedChanges: false, changedSlots: [], summaryLabel: '' }
  }

  let summaryLabel = '应用新光路配置'
  if (hop1Changed && firstHopName && changedSlots.length === 1) {
    summaryLabel = `切至 ${firstHopName}`
  } else if (exitChanged && !hop1Changed) {
    summaryLabel =
      draft.topology === 'chain' ? '切换链式纯净落地' : '切回单跳直达'
  }

  return {
    hasStagedChanges: true,
    changedSlots,
    summaryLabel,
  }
}

export function diagnoseSessionErrorSlot(
  errorText: string | null,
  hasDeclaredInsecureHop: boolean,
  allowInsecureTls: boolean,
  topology: 'single' | 'chain',
): HopFaultDiagnosis | null {
  if (!errorText) return null
  const upper = errorText.toUpperCase()

  if (
    upper.includes('FRONT_TLS_FAILED') ||
    upper.includes('PING_TLS_FAILED') ||
    errorText.includes('自签证书') ||
    (!allowInsecureTls && hasDeclaredInsecureHop)
  ) {
    return {
      slot: 'hop1',
      shortTitle: '#1 前置节点 TLS 证书被拒',
      detail: errorText,
      remedyKind: 'enable_insecure_tls',
      remedyLabel: '开启自签兼容并立即重连',
    }
  }

  if (
    upper.includes('EXIT_SOCKS5_AUTH_FAILED') ||
    errorText.includes('出口认证失败')
  ) {
    return {
      slot: 'hop2',
      shortTitle: '#2 住宅 SOCKS5 账号密码错误',
      detail: errorText,
      remedyKind: 'focus_exit_vault',
      remedyLabel: '核对 #2 落地账号密码',
    }
  }

  if (
    topology === 'chain' &&
    (errorText.includes('verified HTTPS probe') ||
      upper.includes('CHAIN_PROBE_FAILED') ||
      upper.includes('UNEXPECTED_EOF'))
  ) {
    return {
      slot: 'hop2',
      shortTitle: '链式 HTTPS 探测被中断 (UNEXPECTED_EOF)',
      detail:
        'Cloudflare CDN 节点不支持双节点互相串联（hops=2），或 #1 限制了非 80/443 的 #2 落地端口。请先切回单跳验证 #1 是否畅通，或更换非 CDN 中转 / 核对 #2 落地信息。',
      remedyKind: 'switch_single_test',
      remedyLabel: '先切单跳验证 #1',
    }
  }

  if (
    upper.includes('EXIT_DIAL_FAILED') ||
    upper.includes('EXIT_TLS_FAILED') ||
    upper.includes('EXIT_IP_CHANGED') ||
    upper.includes('EXIT_IP_INCONSISTENT') ||
    upper.includes('EXIT_IP_UNAVAILABLE') ||
    errorText.includes('第 2 跳')
  ) {
    return {
      slot: 'hop2',
      shortTitle: '#2 静态落地出口超时或异常',
      detail: errorText,
      remedyKind: topology === 'chain' ? 'switch_single_test' : 'focus_exit_vault',
      remedyLabel:
        topology === 'chain' ? '先切单跳验证 #1 是否畅通' : '检查落地出口配置',
    }
  }

  if (
    upper.includes('FRONT_DIAL_TIMEOUT') ||
    upper.includes('DNS_RESOLVE_FAILED') ||
    upper.includes('CHAIN_PROBE_FAILED') ||
    errorText.includes('前置节点')
  ) {
    return {
      slot: 'hop1',
      shortTitle: '#1 前置节点握手超时或不可达',
      detail: errorText,
      remedyKind: 'pick_fastest_hop1',
      remedyLabel: '自动测速并换最快节点',
    }
  }

  return {
    slot: 'gear',
    shortTitle: '链路启动受阻',
    detail: errorText,
    remedyKind: null,
    remedyLabel: null,
  }
}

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
    if (node.rejection || isInfoAnnouncementNode(node)) continue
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

export function assignChainHopRole(
  current: string[],
  nodeId: string,
  role: 'relay' | 'exit',
): string[] {
  const filtered = current.filter((id) => id !== nodeId)
  if (role === 'relay') {
    return [nodeId, ...filtered].slice(0, 6)
  }
  if (filtered.length === 0) {
    return [nodeId]
  }
  return [filtered[0], nodeId, ...filtered.slice(1)].slice(0, 6)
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

export function formatSignalBars(delay?: OmniNodeDelayResult): 0 | 1 | 2 | 3 {
  if (!delay || !delay.healthy || delay.delayMs <= 0) return 0
  if (delay.delayMs < 110) return 3
  if (delay.delayMs < 220) return 2
  return 1
}

export function formatPingErrorLabel(delay?: OmniNodeDelayResult): string {
  switch (delay?.errorCode) {
    case 'PING_TLS_FAILED':
      return '证书失败'
    case 'PING_DNS_FAILED':
      return 'DNS 失败'
    case 'PING_TIMEOUT':
      return '超时'
    case 'ADAPTER_UNSUPPORTED':
      return '不支持'
    default:
      return '连接失败'
  }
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

export function formatEngineModeLabel(mode?: string | null): string {
  switch (mode) {
    case 'hybrid_xray_mihomo':
      return 'Xray + Mihomo 双核桥接'
    case 'xray_direct':
    case 'xray_only':
      return 'Xray 抗审查直驱'
    case 'mihomo_only':
      return 'Mihomo 智能分流内核'
    default:
      return '双核自适应调度'
  }
}

export function formatTunFallbackNotice(reason?: string | null): string {
  if (!reason) return ''
  if (reason.includes('ELEVATION_REQUIRED')) {
    return '当前以普通权限运行且尚未安装免管理员 TUN 后台服务，已自动切换为「系统代理」完成连接（点击右侧「一键安装免管理员服务」授权一次，此后双击即用 TUN，或右键管理员启动）。'
  }
  if (reason.includes('SYSTEM_PROXY_CONFLICT')) {
    return '检测到其他代理程序正在占用系统代理，已改为仅本地端口监听模式，避免冲突。'
  }
  return `TUN 虚拟网卡未能启用，已自动切换为「系统代理」继续运行（${reason}）。`
}

export function formatConflictBannerDetail(
  report?: OmniProxyConflictReport | null,
): string {
  if (!report || !report.hasConflict) return ''
  if (report.summary && report.summary.trim().length > 0) {
    return report.summary
  }
  const parts: string[] = []
  if (report.portHolderPid) {
    parts.push(
      `端口 ${report.desiredPort} 被 ${report.portHolderName ?? '未知进程'} (PID ${report.portHolderPid}) 占用`,
    )
  }
  if (report.conflictingServices.length > 0) {
    parts.push(`冲突服务：${report.conflictingServices.join('、')}`)
  }
  if (report.conflictingProcesses.length > 0) {
    parts.push(
      `冲突进程：${report.conflictingProcesses.map((p) => `${p.name}(${p.pid})`).join('、')}`,
    )
  }
  if (report.externalSystemProxyServer) {
    parts.push(
      `外部系统代理指向 ${report.externalSystemProxyServer}（会绕过 TUN）`,
    )
  }
  return parts.join('；') || '检测到外部代理冲突，建议点击右侧按钮接管。'
}
