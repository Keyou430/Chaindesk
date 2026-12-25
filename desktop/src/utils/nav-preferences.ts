const MINIMAL_NAV_STORAGE_KEY = 'omniproxy.minimalNav'
const MINIMAL_NAV_EVENT = 'omniproxy:minimal-nav-changed'

export function readMinimalNavPreference(): boolean {
  try {
    const raw = window.localStorage.getItem(MINIMAL_NAV_STORAGE_KEY)
    return raw === null ? true : raw === 'true'
  } catch {
    return true
  }
}

export function writeMinimalNavPreference(enabled: boolean): void {
  try {
    window.localStorage.setItem(
      MINIMAL_NAV_STORAGE_KEY,
      enabled ? 'true' : 'false',
    )
    window.dispatchEvent(
      new CustomEvent(MINIMAL_NAV_EVENT, { detail: enabled }),
    )
  } catch {
    // ignore storage errors
  }
}

export function subscribeMinimalNavPreference(
  listener: (enabled: boolean) => void,
): () => void {
  const onChange = () => {
    listener(readMinimalNavPreference())
  }
  window.addEventListener(MINIMAL_NAV_EVENT, onChange)
  window.addEventListener('storage', onChange)
  return () => {
    window.removeEventListener(MINIMAL_NAV_EVENT, onChange)
    window.removeEventListener('storage', onChange)
  }
}
