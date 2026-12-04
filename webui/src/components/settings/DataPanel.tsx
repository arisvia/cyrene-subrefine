import { type Component, Show, createSignal } from 'solid-js'
import { useI18n } from '@/i18n'
import { apiPost } from '@/lib/api'
import { useKeysStore } from '@/stores/keys'
import { useSubscriptionsStore } from '@/stores/subscriptions'
import {
  Alert, Badge, Button, Card, Checkbox, FileUpload, FormField, Select,
  IconAlertTriangle, IconDownload, IconInfo, IconUpload, modal, toast,
} from 'cyrene-ui'

interface RestoreResult {
  status: string
  keys: number
  subscriptions: number
  preserved_keys: number
}

export const DataPanel: Component = () => {
  const { t } = useI18n()
  const subsStore = useSubscriptionsStore()
  const keysStore = useKeysStore()

  const [includeSecrets, setIncludeSecrets] = createSignal(true)
  const [downloading, setDownloading] = createSignal(false)
  const [restoreFile, setRestoreFile] = createSignal<File | null>(null)
  const [restoreMode, setRestoreMode] = createSignal<'merge' | 'replace'>('merge')
  const [restoring, setRestoring] = createSignal(false)

  async function handleDownloadBackup() {
    if (downloading()) return
    setDownloading(true)
    try {
      const redact = includeSecrets() ? '0' : '1'
      const res = await fetch(`/api/admin/backup?redact=${redact}`, { credentials: 'same-origin' })
      if (!res.ok) {
        const errJson = await res.json().catch(() => ({}))
        throw new Error(errJson.error || `HTTP ${res.status}`)
      }
      const blob = await res.blob()
      const a = document.createElement('a')
      const url = URL.createObjectURL(blob)
      a.href = url
      const dateStr = new Date().toISOString().slice(0, 10)
      a.download = `cyrene-subrefine-backup-${dateStr}${includeSecrets() ? '' : '-redacted'}.json`
      document.body.appendChild(a)
      a.click()
      document.body.removeChild(a)
      URL.revokeObjectURL(url)
      toast.success(t('settings.dataSection.exportSuccess'))
    } catch (err) {
      toast.error(t('settings.dataSection.exportFailed', {
        reason: err instanceof Error ? err.message : 'unknown error',
      }))
    } finally {
      setDownloading(false)
    }
  }

  async function handleRestoreSubmit() {
    const file = restoreFile()
    if (!file || restoring()) return

    let parsed: unknown
    try {
      parsed = JSON.parse(await file.text())
    } catch {
      toast.error(t('settings.dataSection.invalidJson'))
      return
    }

    const modeLabel = restoreMode() === 'replace'
      ? t('settings.dataSection.modeReplaceShort')
      : t('settings.dataSection.modeMergeShort')

    const ok = await modal.confirm({
      title: t('settings.dataSection.restoreConfirmTitle'),
      message: t('settings.dataSection.restoreConfirmMessage', { file: file.name, mode: modeLabel }),
      variant: restoreMode() === 'replace' ? 'danger' : 'warning',
    })
    if (!ok) return

    setRestoring(true)
    try {
      const res = await apiPost<RestoreResult>('/api/admin/restore', {
        mode: restoreMode(),
        backup: parsed,
      }, { silent: true })
      setRestoreFile(null)
      subsStore.invalidate()
      await Promise.all([subsStore.load(true), keysStore.load()])
      toast.success(t('settings.dataSection.restoreSuccess', {
        subs: res.subscriptions,
        keys: res.keys,
      }))
    } catch (err) {
      toast.error(t('settings.dataSection.restoreFailed', {
        reason: err instanceof Error ? err.message : 'unknown error',
      }))
    } finally {
      setRestoring(false)
    }
  }

  return (
    <div class="space-y-6">
      <Card class="p-5 space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-subtle/50 pb-3">
          <div class="flex items-center gap-2.5">
            <IconDownload size={18} class="text-accent shrink-0" />
            <div>
              <h3 class="text-sm font-semibold text-foreground">{t('settings.dataSection.backupTitle')}</h3>
              <p class="text-xs text-muted">{t('settings.dataSection.backupSubtitle')}</p>
            </div>
          </div>
          <Badge tone="blue">{t('settings.dataSection.snapshotBadge')}</Badge>
        </div>

        <div class="p-4 rounded-xl bg-surface-inset">
          <Checkbox
            checked={includeSecrets()}
            onChange={setIncludeSecrets}
            label={t('settings.dataSection.includeSecrets')}
            description={
              <div class="flex items-center gap-1.5 mt-1 text-xs">
                <Show
                  when={includeSecrets()}
                  fallback={
                    <span class="text-faint flex items-center gap-1">
                      <IconInfo size={13} class="text-info shrink-0" />
                      <span>{t('settings.dataSection.secretsSafe')}</span>
                    </span>
                  }
                >
                  <span class="text-warning flex items-center gap-1">
                    <IconAlertTriangle size={13} class="text-warning shrink-0" />
                    <span>{t('settings.dataSection.secretsWarning')}</span>
                  </span>
                </Show>
              </div>
            }
          />
        </div>

        <div class="flex justify-end">
          <Button variant="primary" size="sm" loading={downloading()} onClick={() => void handleDownloadBackup()}>
            <IconDownload size={14} />
            {t('settings.dataSection.downloadBackup')}
          </Button>
        </div>
      </Card>

      <Card class="p-5 space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-subtle/50 pb-3">
          <div class="flex items-center gap-2.5">
            <IconUpload size={18} class="text-warning shrink-0" />
            <div>
              <h3 class="text-sm font-semibold text-foreground">{t('settings.dataSection.restoreTitle')}</h3>
              <p class="text-xs text-muted">{t('settings.dataSection.restoreSubtitle')}</p>
            </div>
          </div>
          <Badge tone="amber">{t('settings.dataSection.restoreBadge')}</Badge>
        </div>

        <div class="p-4 rounded-xl bg-surface-inset space-y-4">
          <FormField label={t('settings.dataSection.backupFileLabel')} hint={t('settings.dataSection.backupFileHint')}>
            <FileUpload
              accept=".json"
              value={restoreFile()}
              onChange={setRestoreFile}
              placeholder={t('settings.dataSection.dropHint')}
              hint={t('settings.dataSection.supportedFormats')}
            />
          </FormField>

          <FormField label={t('settings.dataSection.strategyLabel')} hint={t('settings.dataSection.strategyHint')}>
            <Select
              value={restoreMode()}
              options={[
                { value: 'merge', label: t('settings.dataSection.modeMergeLabel') },
                { value: 'replace', label: t('settings.dataSection.modeReplaceLabel') },
              ]}
              onChange={v => setRestoreMode(v as 'merge' | 'replace')}
            />
          </FormField>
        </div>

        <Alert variant="warning" title={t('settings.dataSection.noticeTitle')}>
          {t('settings.dataSection.noticeBody')}
        </Alert>

        <div class="flex justify-end">
          <Button
            variant="danger"
            size="sm"
            disabled={!restoreFile()}
            loading={restoring()}
            onClick={() => void handleRestoreSubmit()}
          >
            <IconUpload size={14} />
            {t('settings.dataSection.startRestore')}
          </Button>
        </div>
      </Card>
    </div>
  )
}
