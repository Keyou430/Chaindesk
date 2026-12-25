import { useSyncExternalStore } from 'react'

import type {
  OmniCompileResult,
  OmniEnvironmentAuditReport,
  OmniNode,
  OmniNodeDelayResult,
  OmniSavedExitProfile,
  OmniSubscriptionMetadata,
  OmniUnlockResult,
} from '@/services/bindings'

import type {
  CommittedSessionSnapshot,
  InspectorTab,
  OpticalSlotKey,
} from './helpers'

export type OpticalViewMode = 'zen' | 'workbench'

const VIEW_MODE_STORAGE_KEY = 'omniproxy.opticalViewMode.v1'
const STUDIO_PREFS_KEY = 'omniproxy.studioPrefs.v1'

export interface StudioRuntimeSnapshot {
  viewMode: OpticalViewMode
  activeSlot: OpticalSlotKey
  inspectorTab: InspectorTab
  rawInput: string
  remoteUrl: string
  profileName: string
  subMeta: OmniSubscriptionMetadata | null
  delayMap: Record<string, OmniNodeDelayResult>
  detectedFormat: string | null
  nodes: OmniNode[]
  selectedHops: string[]
  topology: 'single' | 'chain'
  preset: 'allProxy' | 'chinaDirect'
  sortByDelay: boolean
  enableUdp: boolean
  blockQuic: boolean
  allowInsecureTls: boolean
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
  exitUsername: string
  exitPassword: string
  exitLabel: string
  activeSavedExitId: string | null
  savedExits: OmniSavedExitProfile[]
  mergeYaml: string
  jsScript: string
  compiled: OmniCompileResult | null
  unlockResults: OmniUnlockResult[]
  auditReport: OmniEnvironmentAuditReport | null
  committedSession: CommittedSessionSnapshot | null
}

function readInitialViewMode(): OpticalViewMode {
  try {
    const saved = window.localStorage.getItem(VIEW_MODE_STORAGE_KEY)
    if (saved === 'zen') return 'zen'
  } catch {
    // ignore storage errors
  }
  return 'workbench'
}

function loadInitialStudioSnapshot(): StudioRuntimeSnapshot {
  const base: StudioRuntimeSnapshot = {
    viewMode: readInitialViewMode(),
    activeSlot: 'hop1',
    inspectorTab: 'exit_shield',
    rawInput: '',
    remoteUrl: '',
    profileName: '',
    subMeta: null,
    delayMap: {},
    detectedFormat: null,
    nodes: [],
    selectedHops: [],
    topology: 'single',
    preset: 'chinaDirect',
    sortByDelay: true,
    enableUdp: false,
    blockQuic: true,
    allowInsecureTls: false,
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
    exitUsername: '',
    exitPassword: '',
    exitLabel: '',
    activeSavedExitId: null,
    savedExits: [],
    mergeYaml: '',
    jsScript: '',
    compiled: null,
    unlockResults: [],
    auditReport: null,
    committedSession: null,
  }
  try {
    const raw = window.localStorage.getItem(STUDIO_PREFS_KEY)
    if (!raw) return base
    const parsed = JSON.parse(raw) as Partial<StudioRuntimeSnapshot>
    const topology = parsed.topology === 'chain' ? 'chain' : 'single'
    return {
      ...base,
      remoteUrl: typeof parsed.remoteUrl === 'string' ? parsed.remoteUrl : '',
      topology,
      activeSlot: topology === 'chain' ? 'hop2' : 'hop1',
      preset: parsed.preset === 'allProxy' ? 'allProxy' : 'chinaDirect',
      sortByDelay:
        typeof parsed.sortByDelay === 'boolean' ? parsed.sortByDelay : true,
      enableUdp: Boolean(parsed.enableUdp),
      blockQuic:
        typeof parsed.blockQuic === 'boolean' ? parsed.blockQuic : true,
      allowInsecureTls: Boolean(parsed.allowInsecureTls),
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

let storeState: StudioRuntimeSnapshot | null = null
const listeners = new Set<() => void>()

export function getStudioStore(): StudioRuntimeSnapshot {
  if (!storeState) {
    storeState = loadInitialStudioSnapshot()
  }
  return storeState
}

function persistPreferences(snap: StudioRuntimeSnapshot): void {
  try {
    window.localStorage.setItem(VIEW_MODE_STORAGE_KEY, snap.viewMode)
    window.localStorage.setItem(
      STUDIO_PREFS_KEY,
      JSON.stringify({
        remoteUrl: snap.remoteUrl,
        topology: snap.topology,
        preset: snap.preset,
        sortByDelay: snap.sortByDelay,
        enableUdp: snap.enableUdp,
        blockQuic: snap.blockQuic,
        allowInsecureTls: snap.allowInsecureTls,
        enableFragment: snap.enableFragment,
        fragmentPackets: snap.fragmentPackets,
        fragmentLength: snap.fragmentLength,
        fragmentDelay: snap.fragmentDelay,
        enableNoise: snap.enableNoise,
        enableMux: snap.enableMux,
        enableSystemProxy: snap.enableSystemProxy,
        enableTunMode: snap.enableTunMode,
      }),
    )
  } catch {
    // ignore storage quota errors
  }
}

export function patchStudioStore(
  patch:
    | Partial<StudioRuntimeSnapshot>
    | ((prev: StudioRuntimeSnapshot) => Partial<StudioRuntimeSnapshot>),
): void {
  const current = getStudioStore()
  const resolved = typeof patch === 'function' ? patch(current) : patch
  const next: StudioRuntimeSnapshot = { ...current, ...resolved }
  storeState = next
  persistPreferences(next)
  for (const listener of listeners) {
    listener()
  }
}

function subscribeStudioStore(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function useStudioStore(): StudioRuntimeSnapshot {
  return useSyncExternalStore(
    subscribeStudioStore,
    getStudioStore,
    getStudioStore,
  )
}
