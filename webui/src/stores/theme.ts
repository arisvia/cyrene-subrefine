import {
  createThemeStore,
  THEME_COLOR_OPTIONS,
  type ThemeColorId,
  type ThemeColorOption,
  type ThemeMode,
  type ThemeStore,
} from 'cyrene-ui'

export {
  THEME_COLOR_OPTIONS,
  type ThemeColorId,
  type ThemeColorOption,
  type ThemeMode,
  type ThemeStore,
}

let _themeStore: ThemeStore | null = null

export function useThemeStore(): ThemeStore {
  if (!_themeStore) {
    _themeStore = createThemeStore({ storagePrefix: 'cyrene-subrefine' })
  }
  return _themeStore
}
