import { type Component, For, Show } from 'solid-js'
import { useI18n, setLocale, type Locale } from '@/i18n'
import { useThemeStore } from '@/stores/theme'
import { Badge, Card, Segmented, IconCheck, IconGlobe, IconMoon, IconPalette, IconSun } from 'cyrene-ui'

export const AppearancePanel: Component = () => {
  const { t, locale } = useI18n()
  const theme = useThemeStore()

  const localeOptions: { value: Locale; label: string }[] = [
    { value: 'zh-CN', label: '简体中文' },
    { value: 'en-US', label: 'English' },
  ]

  return (
    <div class="space-y-6">
      <Card class="p-5 space-y-5">
        <div class="flex items-center justify-between border-b border-subtle/50 pb-3">
          <div class="flex items-center gap-2.5">
            <IconPalette size={18} class="text-accent" />
            <div>
              <h3 class="text-sm font-semibold text-foreground">{t('settings.appearance.themeCardTitle')}</h3>
              <p class="text-xs text-muted">{t('settings.appearance.themeCardSubtitle')}</p>
            </div>
          </div>
          <Badge tone="purple">Cyrene Spectrum</Badge>
        </div>

        <div class="p-4 rounded-xl bg-surface-inset flex flex-wrap items-center justify-between gap-4">
          <div>
            <div class="text-xs font-medium text-foreground">{t('settings.appearance.themeModeTitle')}</div>
            <div class="text-2xs text-faint mt-0.5">{t('settings.appearance.themeModeSubtitle')}</div>
          </div>
          <Segmented
            size="sm"
            value={theme.mode()}
            onChange={mode => theme.setMode(mode)}
            options={[
              { value: 'dark', label: t('settings.appearance.themeModeDark'), icon: <IconMoon size={13} /> },
              { value: 'light', label: t('settings.appearance.themeModeLight'), icon: <IconSun size={13} /> },
            ]}
          />
        </div>

        <div class="p-4 rounded-xl bg-surface-inset space-y-3">
          <div>
            <div class="text-xs font-medium text-foreground">{t('settings.appearance.themeColorTitle')}</div>
            <div class="text-2xs text-faint mt-0.5">{t('settings.appearance.themeColorSubtitle')}</div>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <For each={theme.colorOptions}>
              {opt => {
                const isActive = () => theme.color() === opt.id
                return (
                  <button
                    type="button"
                    aria-pressed={isActive()}
                    onClick={() => theme.setColor(opt.id)}
                    class={`group relative flex flex-col gap-2 p-3.5 rounded-xl border text-left transition-all cursor-pointer ${
                      isActive()
                        ? 'bg-accent/10 border-accent shadow-xs ring-1 ring-accent/30'
                        : 'bg-surface-inset/50 border-subtle hover:bg-hover/60 hover:border-glass-border-hover'
                    }`}
                  >
                    <div class="flex items-center justify-between gap-2 w-full">
                      <div class="flex items-center gap-2 min-w-0">
                        <div class="flex items-center gap-1 shrink-0">
                          <span
                            class="w-3.5 h-3.5 rounded-full shadow-xs border border-white/20"
                            style={{ background: opt.primary }}
                          />
                          <span
                            class="w-3.5 h-3.5 rounded-full shadow-xs border border-white/20"
                            style={{ background: opt.secondary }}
                          />
                        </div>
                        <span class="text-xs font-semibold text-foreground truncate">
                          {locale() === 'en-US' ? opt.labelEn : opt.label}
                        </span>
                      </div>
                      <Show when={isActive()}>
                        <div class="w-5 h-5 rounded-full bg-accent text-on-accent flex items-center justify-center shrink-0 animate-scale-in">
                          <IconCheck size={12} />
                        </div>
                      </Show>
                    </div>
                    <div class="text-2xs text-muted truncate">
                      {locale() === 'en-US' ? opt.descriptionEn : opt.description}
                    </div>
                  </button>
                )
              }}
            </For>
          </div>
        </div>
      </Card>

      <Card class="p-5 space-y-4">
        <div class="flex items-center justify-between border-b border-subtle/50 pb-3">
          <div class="flex items-center gap-2.5">
            <IconGlobe size={18} class="text-accent" />
            <div>
              <h3 class="text-sm font-semibold text-foreground">{t('settings.appearance.languageTitle')}</h3>
              <p class="text-xs text-muted">{t('settings.appearance.languageSubtitle')}</p>
            </div>
          </div>
          <Badge tone="teal">{locale() === 'en-US' ? 'English' : '简体中文'}</Badge>
        </div>

        <div class="p-4 rounded-xl bg-surface-inset flex flex-wrap items-center justify-between gap-4">
          <div>
            <div class="text-xs font-medium text-foreground">{t('settings.language')}</div>
            <div class="text-2xs text-faint mt-0.5">{t('settings.appearance.languageDesc')}</div>
          </div>
          <Segmented size="sm" value={locale()} onChange={setLocale} options={localeOptions} />
        </div>
      </Card>
    </div>
  )
}
