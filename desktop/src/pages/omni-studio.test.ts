import { describe, expect, it } from 'vitest'

import type { OmniNode, OmniNodeDelayResult } from '@/services/bindings'

import {
  engineBadgeColor,
  extractDeepLinkTarget,
  filterAndSortNodes,
  formatSubscriptionQuota,
  latencyBadgeColor,
  parseQuickExitLine,
  pickFastestHealthyNodeId,
  selectNodeForTopology,
  toggleHopSelection,
} from './omni-studio'

describe('OmniStudio helpers', () => {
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
      latencyBadgeColor({ nodeId: '1', name: 'hk', delayMs: 65, healthy: true }),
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
    expect(extractDeepLinkTarget('vless://uuid@edge.example.com:443#HK')).toEqual(
      {
        kind: 'raw',
        value: 'vless://uuid@edge.example.com:443#HK',
      },
    )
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
      parseQuickExitLine('socks5://alice:sec%401@us-isp.example.net:9050#US-ISP'),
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
})
