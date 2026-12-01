import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const LEGACY_THEME = ['subrefine', 'theme'].join('-')
const LEGACY_THEME_COLOR = ['subrefine', 'theme-color'].join('-')
const LEGACY_LOCALE = ['subrefine', 'locale'].join('_')
const LEGACY_TOKEN = ['subrefine', 'admin', 'token'].join('_')

// happy-dom v20 delegates localStorage to Node's flagged implementation, so
// the test environment has none; stub a minimal Storage to exercise the module.
function createStorageStub(): Storage {
  const map = new Map<string, string>()
  return {
    get length() { return map.size },
    clear: () => map.clear(),
    getItem: (key: string) => map.get(key) ?? null,
    key: (index: number) => [...map.keys()][index] ?? null,
    removeItem: (key: string) => { map.delete(key) },
    setItem: (key: string, value: string) => { map.set(key, String(value)) },
  }
}

// The module under test is a run-once side effect (imported by index.tsx
// before render). Each case must re-execute it against freshly seeded
// storage, so a static import cannot work: vi.resetModules() + dynamic
// import deliberately re-crosses the module-loading boundary.
async function runMigration() {
  vi.resetModules()
  await import('../migrate-legacy-storage')
}

describe('legacy storage migration', () => {
  beforeEach(() => {
    vi.stubGlobal('localStorage', createStorageStub())
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('moves theme, theme-color and locale to the cyrene-subrefine namespace', async () => {
    localStorage.setItem(LEGACY_THEME, 'light')
    localStorage.setItem(LEGACY_THEME_COLOR, 'mint')
    localStorage.setItem(LEGACY_LOCALE, 'en-US')
    localStorage.setItem(LEGACY_TOKEN, 'stale-credential')

    await runMigration()

    expect(localStorage.getItem('cyrene-subrefine-theme')).toBe('light')
    expect(localStorage.getItem('cyrene-subrefine-theme-color')).toBe('mint')
    expect(localStorage.getItem('cyrene-subrefine_locale')).toBe('en-US')
    expect(localStorage.getItem(LEGACY_THEME)).toBeNull()
    expect(localStorage.getItem(LEGACY_THEME_COLOR)).toBeNull()
    expect(localStorage.getItem(LEGACY_LOCALE)).toBeNull()
    // The credential must never survive the migration.
    expect(localStorage.getItem(LEGACY_TOKEN)).toBeNull()
  })

  it('never clobbers values already stored under the new keys', async () => {
    localStorage.setItem(LEGACY_THEME, 'light')
    localStorage.setItem('cyrene-subrefine-theme', 'dark')

    await runMigration()

    expect(localStorage.getItem('cyrene-subrefine-theme')).toBe('dark')
    expect(localStorage.getItem(LEGACY_THEME)).toBeNull()
  })
})
