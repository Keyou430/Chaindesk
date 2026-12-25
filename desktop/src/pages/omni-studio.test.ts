import { describe, expect, it, vi } from 'vitest'

import {
  applyShieldGearPreset,
  assignChainHopRole,
  captureSessionSnapshot,
  computeStagedSessionDiff,
  deriveShieldGear,
  detectNodeRegion,
  diagnoseSessionErrorSlot,
  engineBadgeColor,
  extractDeepLinkTarget,
  filterAndSortNodes,
  formatConflictBannerDetail,
  formatPingErrorLabel,
  formatSignalBars,
  formatSubscriptionQuota,
  formatTunFallbackNotice,
  groupAvailableRegions,
  latencyBadgeColor,
  parseQuickExitLine,
  partitionSubscriptionNodes,
  pickFastestHealthyNodeId,
  selectNodeForTopology,
  toggleHopSelection,
} from '@/components/omni-studio/helpers'
import {
  getStudioStore,
  patchStudioStore,
} from '@/components/omni-studio/studio-store'
import type { OmniNode, OmniNodeDelayResult } from '@/services/bindings'

describe('OmniStudio helpers', () => {
  it('restores the committed password without persisting credentials or the session snapshot', () => {
    const storage = new Map<string, string>()
    vi.stubGlobal('window', {
      localStorage: {
        getItem: (key: string) => storage.get(key) ?? null,
        setItem: (key: string, value: string) => storage.set(key, value),
      },
    })
    try {
      const committed = captureSessionSnapshot({
        ...getStudioStore(),
        exitPassword: 'fixture-original-password',
      })
      patchStudioStore({
        committedSession: committed,
        exitPassword: 'fixture-edited-password',
      })
      patchStudioStore(captureSessionSnapshot(committed))
      expect(getStudioStore().exitPassword).toBe('fixture-original-password')
      const persisted = JSON.parse(
        storage.get('omniproxy.studioPrefs.v1') ?? '{}',
      )
      expect(persisted).not.toHaveProperty('exitPassword')
      expect(persisted).not.toHaveProperty('committedSession')
    } finally {
      vi.unstubAllGlobals()
    }
  })
  it('maintains ordered multi-hop selection up to 6 hops and toggles off cleanly', () => {
    let hops = toggleHopSelection([], 'n1')
    hops = toggleHopSelection(hops, 'n2')
    hops = toggleHopSelection(hops, 'n3')
    expect(hops).toEqual(['n1', 'n2', 'n3'])

    hops = toggleHopSelection(hops, 'n2')
    expect(hops).toEqual(['n1', 'n3'])
  })

  it('replaces node directly in single-hop mode while preserving multi-hop append in chain mode', () => {
    expect(selectNodeForTopology(['n1'], 'n2', 'single')).toEqual(['n2'])
    expect(selectNodeForTopology(['n2'], 'n2', 'single')).toEqual([])
    expect(selectNodeForTopology(['n1'], 'n2', 'chain')).toEqual(['n1', 'n2'])
  })

  it('maps engine hints and measured latencies to semantic badge colors', () => {
    expect(engineBadgeColor('xray')).toBe('secondary')
    expect(engineBadgeColor('mihomo')).toBe('primary')
    expect(engineBadgeColor('both')).toBe('success')
    expect(engineBadgeColor(undefined)).toBe('default')

    expect(latencyBadgeColor(undefined)).toBe('default')
    expect(
      latencyBadgeColor({
        nodeId: '1',
        name: 'hk',
        delayMs: 65,
        healthy: true,
      }),
    ).toBe('success')
    expect(
      latencyBadgeColor({
        nodeId: '2',
        name: 'us',
        delayMs: 210,
        healthy: true,
      }),
    ).toBe('warning')
    expect(
      latencyBadgeColor({
        nodeId: '3',
        name: 'dead',
        delayMs: -1,
        healthy: false,
      }),
    ).toBe('error')
  })

  it('computes human-readable subscription quota percentage safely', () => {
    expect(formatSubscriptionQuota(null)).toBeNull()
    expect(
      formatSubscriptionQuota({
        uploadBytes: 536870912,
        downloadBytes: 1610612736,
        totalBytes: 10737418240,
        remainingBytes: 8589934592,
      }),
    ).toEqual({
      usedGb: '2.00',
      totalGb: '10.00',
      percent: 20,
    })
  })

  it('extracts remote HTTPS subscription URLs from clash://, v2rayng://, and omniproxy:// deep links', () => {
    expect(
      extractDeepLinkTarget(
        'clash://install-config?url=https%3A%2F%2Fsub.example.com%2Ffeed%3Ftoken%3Dabc',
      ),
    ).toEqual({
      kind: 'remote',
      value: 'https://sub.example.com/feed?token=abc',
    })
    expect(
      extractDeepLinkTarget(
        'v2rayng://install-sub?url=https://panel.example.org/s/xyz',
      ),
    ).toEqual({
      kind: 'remote',
      value: 'https://panel.example.org/s/xyz',
    })
    expect(
      extractDeepLinkTarget('vless://uuid@edge.example.com:443#HK'),
    ).toEqual({
      kind: 'raw',
      value: 'vless://uuid@edge.example.com:443#HK',
    })
  })

  it('filters nodes by keyword and sorts healthy measured delays ascending', () => {
    const nodes: OmniNode[] = [
      {
        id: 'a',
        name: 'Tokyo Slow',
        protocol: 'vless',
        server: 'jp1.example.com',
        port: 443,
        options: {},
        rejection: '',
      },
      {
        id: 'b',
        name: 'Tokyo Fast',
        protocol: 'anytls',
        server: 'jp2.example.com',
        port: 443,
        options: {},
        rejection: '',
      },
      {
        id: 'c',
        name: 'Frankfurt',
        protocol: 'tuic',
        server: 'de1.example.com',
        port: 443,
        options: {},
        rejection: '',
      },
    ]
    const delays: Record<string, OmniNodeDelayResult> = {
      a: { nodeId: 'a', name: 'Tokyo Slow', delayMs: 185, healthy: true },
      b: { nodeId: 'b', name: 'Tokyo Fast', delayMs: 42, healthy: true },
      c: { nodeId: 'c', name: 'Frankfurt', delayMs: -1, healthy: false },
    }

    const sorted = filterAndSortNodes(nodes, 'tokyo', true, delays)
    expect(sorted.map((n) => n.id)).toEqual(['b', 'a'])
    expect(pickFastestHealthyNodeId(nodes, delays)).toBe('b')
  })

  it('parses all common residential SOCKS5 exit formats in one paste', () => {
    expect(parseQuickExitLine('154.12.34.56:10800:user01:p@ss:word')).toEqual({
      label: '154.12.34.56:10800',
      host: '154.12.34.56',
      port: '10800',
      username: 'user01',
      password: 'p@ss:word',
    })
    expect(
      parseQuickExitLine(
        'socks5://alice:sec%401@us-isp.example.net:9050#US-ISP',
      ),
    ).toEqual({
      label: 'US-ISP',
      host: 'us-isp.example.net',
      port: '9050',
      username: 'alice',
      password: 'sec@1',
    })
    expect(parseQuickExitLine('bob:pw123@203.0.113.9:1080')).toEqual({
      label: '203.0.113.9:1080',
      host: '203.0.113.9',
      port: '1080',
      username: 'bob',
      password: 'pw123',
    })
  })

  it('assigns chain hop roles (#1 relay vs #2 exit) and computes signal strength bars', () => {
    expect(assignChainHopRole(['n1', 'n2'], 'n3', 'relay')).toEqual([
      'n3',
      'n1',
      'n2',
    ])
    expect(assignChainHopRole(['n1', 'n2'], 'n3', 'exit')).toEqual([
      'n1',
      'n3',
      'n2',
    ])
    expect(assignChainHopRole([], 'n3', 'exit')).toEqual(['n3'])

    expect(formatSignalBars(undefined)).toBe(0)
    expect(
      formatSignalBars({ nodeId: '1', name: 'hk', delayMs: 80, healthy: true }),
    ).toBe(3)
    expect(
      formatSignalBars({
        nodeId: '2',
        name: 'sg',
        delayMs: 165,
        healthy: true,
      }),
    ).toBe(2)
    expect(
      formatSignalBars({
        nodeId: '3',
        name: 'us',
        delayMs: 280,
        healthy: true,
      }),
    ).toBe(1)

    expect(
      formatPingErrorLabel({
        nodeId: '4',
        name: 'tls',
        delayMs: -1,
        healthy: false,
        errorCode: 'PING_TLS_FAILED',
      }),
    ).toBe('证书失败')
    expect(
      formatPingErrorLabel({
        nodeId: '5',
        name: 'dns',
        delayMs: -1,
        healthy: false,
        errorCode: 'PING_DNS_FAILED',
      }),
    ).toBe('DNS 失败')
    expect(
      formatPingErrorLabel({
        nodeId: '6',
        name: 'to',
        delayMs: -1,
        healthy: false,
        errorCode: 'PING_TIMEOUT',
      }),
    ).toBe('超时')
    expect(
      formatPingErrorLabel({
        nodeId: '7',
        name: 'other',
        delayMs: -1,
        healthy: false,
        errorCode: 'PING_TIMEOUT_OR_FAILED',
      }),
    ).toBe('连接失败')
  })

  it('purifies subscription nodes by extracting fake announcement entries and folding rejected nodes', () => {
    const rawNodes: OmniNode[] = [
      {
        id: 'info1',
        name: '建议一天更新一次订阅',
        protocol: 'ss',
        server: '127.0.0.1',
        port: 888,
        options: {},
        rejection: '',
      },
      {
        id: 'info2',
        name: '剩余流量：68.5 GB',
        protocol: 'ss',
        server: 'notice.example.com',
        port: 443,
        options: {},
        rejection: '',
      },
      {
        id: 'ipv6',
        name: '英国-IPv6',
        protocol: 'vless',
        server: '2001:db8::1',
        port: 443,
        options: {},
        rejection: 'FRONT_ENDPOINT_INVALID',
      },
      {
        id: 'jp1',
        name: '日本电信优化-1',
        protocol: 'vless',
        server: 'jp.example.com',
        port: 443,
        options: {},
        rejection: '',
      },
      {
        id: 'hk1',
        name: '香港原生ip 02',
        protocol: 'anytls',
        server: 'hk.example.com',
        port: 443,
        options: {},
        rejection: '',
        declaredInsecureTls: true,
      },
    ]

    const partitioned = partitionSubscriptionNodes(rawNodes)
    expect(partitioned.infoAnnouncements).toEqual([
      '建议一天更新一次订阅',
      '剩余流量：68.5 GB',
    ])
    expect(partitioned.incompatibleNodes.map((n) => n.id)).toEqual(['ipv6'])
    expect(partitioned.cleanNodes.map((n) => n.id)).toEqual(['jp1', 'hk1'])

    expect(detectNodeRegion('日本电信优化-1').code).toBe('JP')
    expect(detectNodeRegion('香港原生ip 02').code).toBe('HK')
    expect(detectNodeRegion('美国 凤凰城 01').code).toBe('US')
    expect(
      groupAvailableRegions(partitioned.cleanNodes).map((g) => g.code),
    ).toEqual(['ALL', 'HK', 'JP'])
  })

  it('derives 3-gear shield presets, computes staged session diffs, and maps hop-level faults', () => {
    const stealth = applyShieldGearPreset('stealth')
    expect(deriveShieldGear(stealth)).toBe('stealth')
    expect(deriveShieldGear(applyShieldGearPreset('speed'))).toBe('speed')
    expect(deriveShieldGear(applyShieldGearPreset('tun'))).toBe('tun')

    const baseSnap = {
      topology: 'chain' as const,
      selectedHops: ['jp1'],
      exitHost: '204.0.62.147',
      exitPort: '10800',
      exitUsername: 'u1',
      exitPassword: 'fixture-password',
      expectedIpv4: '',
      fragmentPackets: 'tlshello',
      fragmentLength: '50-100',
      fragmentDelay: '10-20',
      mergeYaml: '',
      jsScript: '',
      preset: 'chinaDirect' as const,
      enableSystemProxy: true,
      enableTunMode: false,
      enableUdp: false,
      blockQuic: true,
      allowInsecureTls: true,
      enableFragment: false,
      enableNoise: false,
      enableMux: false,
    }
    expect(
      computeStagedSessionDiff(true, baseSnap, baseSnap).hasStagedChanges,
    ).toBe(false)

    for (const [field, value] of Object.entries({
      exitPassword: 'changed-fixture-password',
      expectedIpv4: '203.0.113.7',
      fragmentPackets: '1-3',
      fragmentLength: '60-120',
      fragmentDelay: '20-30',
      mergeYaml: 'log-level: warning',
      jsScript: 'function main(config) { return config; }',
    })) {
      expect(
        computeStagedSessionDiff(true, baseSnap, {
          ...baseSnap,
          [field]: value,
        }).hasStagedChanges,
        field,
      ).toBe(true)
    }

    const committed = captureSessionSnapshot(baseSnap)
    const restored = captureSessionSnapshot(committed)
    expect(restored).toEqual(baseSnap)
    expect(restored.selectedHops).not.toBe(committed.selectedHops)
    expect(
      computeStagedSessionDiff(true, committed, restored).hasStagedChanges,
    ).toBe(false)

    const changedHop = computeStagedSessionDiff(
      true,
      baseSnap,
      { ...baseSnap, selectedHops: ['hk1'] },
      '香港原生ip 02',
    )
    expect(changedHop.hasStagedChanges).toBe(true)
    expect(changedHop.changedSlots).toEqual(['hop1'])
    expect(changedHop.summaryLabel).toBe('切至 香港原生ip 02')

    const tlsFault = diagnoseSessionErrorSlot(
      'FRONT_TLS_FAILED: 前置节点 TLS 证书校验失败',
      true,
      false,
      'single',
    )
    expect(tlsFault?.slot).toBe('hop1')
    expect(tlsFault?.remedyKind).toBe('enable_insecure_tls')

    const exitFault = diagnoseSessionErrorSlot(
      'EXIT_DIAL_FAILED: 第 2 跳固定 SOCKS5 出口连接超时',
      false,
      true,
      'chain',
    )
    expect(exitFault?.slot).toBe('hop2')
    expect(exitFault?.remedyKind).toBe('switch_single_test')

    const chainProbeFault = diagnoseSessionErrorSlot(
      'The complete chain could not complete a verified HTTPS probe. Check the front, exit credentials and network.',
      false,
      false,
      'chain',
    )
    expect(chainProbeFault?.slot).toBe('hop2')
    expect(chainProbeFault?.shortTitle).toContain('UNEXPECTED_EOF')
    expect(chainProbeFault?.remedyKind).toBe('switch_single_test')
  })

  it('explains one-click non-admin TUN service install on elevation fallback', () => {
    const notice = formatTunFallbackNotice(
      'ELEVATION_REQUIRED_FELL_BACK_TO_SYSTEM_PROXY',
    )
    expect(notice).toContain('免管理员')
    expect(notice).toContain('一键安装')
    expect(formatTunFallbackNotice('SYSTEM_PROXY_CONFLICT')).toContain('占用')
    expect(formatTunFallbackNotice(null)).toBe('')
  })

  it('formats manual conflict takeover banner details clearly', () => {
    expect(formatConflictBannerDetail(null)).toBe('')
    const text = formatConflictBannerDetail({
      hasConflict: true,
      desiredPort: 7897,
      portHolderPid: 25708,
      portHolderName: 'verge-mihomo.exe',
      portHolderWhitelisted: true,
      externalSystemProxyServer: '127.0.0.1:7897',
      externalSystemProxyHijacking: true,
      conflictingProcesses: [
        {
          name: 'verge-mihomo.exe',
          pid: 25708,
          kind: 'core',
          holdingPort: 7897,
          elevatedOnly: true,
        },
      ],
      conflictingServices: ['clash_verge_service'],
      needsServiceUpgrade: false,
      summary: null,
    })
    expect(text).toContain('7897')
    expect(text).toContain('clash_verge_service')
    expect(text).toContain('verge-mihomo.exe')
    expect(text).toContain('绕过 TUN')
  })
})
