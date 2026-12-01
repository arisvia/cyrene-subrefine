// One-time migration from the pre-rebrand `subrefine-*` storage keys to the
// `cyrene-subrefine-*` namespace. Executed from index.tsx before render so the
// theme store and i18n read the migrated values on their first access.
// The legacy admin bearer token is removed outright: credentials must not
// linger in localStorage now that auth is an HttpOnly cookie session.
const LEGACY_PREFIX = 'subrefine'
const NEXT_PREFIX = 'cyrene-subrefine'

const MIGRATIONS: ReadonlyArray<readonly [legacy: string, next: string]> = [
  [`${LEGACY_PREFIX}-theme`, `${NEXT_PREFIX}-theme`],
  [`${LEGACY_PREFIX}-theme-color`, `${NEXT_PREFIX}-theme-color`],
  [`${LEGACY_PREFIX}_locale`, `${NEXT_PREFIX}_locale`],
]

try {
  for (const [legacy, next] of MIGRATIONS) {
    const value = localStorage.getItem(legacy)
    if (value !== null) {
      if (localStorage.getItem(next) === null) localStorage.setItem(next, value)
      localStorage.removeItem(legacy)
    }
  }
  localStorage.removeItem(`${LEGACY_PREFIX}_admin_token`)
} catch { /* storage disabled (private mode): nothing to migrate */ }

export {}
