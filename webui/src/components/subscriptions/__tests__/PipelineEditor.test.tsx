import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@solidjs/testing-library'
import { setLocale } from '@/i18n'
import { PipelineEditor } from '../PipelineEditor'
import type { PipelineStep } from '@/types/domain'

setLocale('zh-CN')

function editor(steps: PipelineStep[], onChange = vi.fn()) {
  const view = render(() => <PipelineEditor steps={steps} onChange={onChange} />)
  return { ...view, onChange }
}

describe('PipelineEditor', () => {
  it('renders one row per step and the empty state for none', () => {
    const empty = editor([])
    expect(empty.getByText('未配置算子：原样输出所有源节点')).toBeTruthy()
    expect(empty.queryAllByLabelText('移除')).toHaveLength(0)
    empty.unmount()

    const filled = editor([{ type: 'deduplicate' }, { type: 'sort', by: 'tag', order: 'asc' }])
    expect(filled.queryByText('未配置算子：原样输出所有源节点')).toBeNull()
    expect(filled.queryAllByLabelText('移除')).toHaveLength(2)
  })

  // The editor is controlled: it must report changes through onChange and never
  // keep a mirror, or its reset effect re-triggers itself until the stack dies.
  it('appends a blank filter step without mutating the incoming array', () => {
    const steps: PipelineStep[] = [{ type: 'deduplicate' }]
    const { onChange, getByText } = editor(steps)

    fireEvent.click(getByText('添加算子'))

    expect(onChange).toHaveBeenCalledTimes(1)
    expect(onChange).toHaveBeenCalledWith([{ type: 'deduplicate' }, { type: 'filter', include: '', exclude: '' }])
    expect(steps).toHaveLength(1)
  })

  it('reorders by copying, so the parent array stays untouched', () => {
    const steps: PipelineStep[] = [{ type: 'filter', include: 'HK' }, { type: 'sort', by: 'tag', order: 'asc' }]
    const { onChange, getAllByLabelText } = editor(steps)

    fireEvent.click(getAllByLabelText('下移')[0])

    expect(onChange).toHaveBeenCalledWith([{ type: 'sort', by: 'tag', order: 'asc' }, { type: 'filter', include: 'HK' }])
    expect(steps[0].type).toBe('filter')
  })

  it('removes a step by index', () => {
    const steps: PipelineStep[] = [{ type: 'deduplicate' }, { type: 'rename', pattern: '^HK', repl: '[$1] ' }]
    const { onChange, getAllByLabelText } = editor(steps)

    fireEvent.click(getAllByLabelText('移除')[0])

    expect(onChange).toHaveBeenCalledWith([{ type: 'rename', pattern: '^HK', repl: '[$1] ' }])
  })

  it('drops previous operator fields when switching step type', () => {
    const steps: PipelineStep[] = [{ type: 'filter', include: 'HK', types: ['vless'] }]
    const { onChange, getByLabelText } = editor(steps)

    fireEvent.click(getByLabelText('管线算子'))
    fireEvent.click(screen.getByText('排序'))

    expect(onChange).toHaveBeenCalledWith([{ type: 'sort', by: 'tag', order: 'asc' }])
  })

  it('toggles region chips on filter and enables regex sort / renameDuplicates / UDP', () => {
    const onChange = vi.fn()
    const { unmount } = editor([{ type: 'filter' }], onChange)
    fireEvent.click(screen.getAllByRole('button', { name: 'HK' })[0])
    expect(onChange).toHaveBeenCalledWith([{ type: 'filter', regions: ['HK'] }])
    unmount()

    const onSortChange = vi.fn()
    const sortView = editor([{ type: 'sort', by: 'regex', sort_patterns: ['HK'] }], onSortChange)
    fireEvent.input(sortView.getByLabelText('正则权重规则（自上而下优先，每行一条）'), {
      target: { value: 'HK\nJP' },
    })
    expect(onSortChange).toHaveBeenCalledWith([{ type: 'sort', by: 'regex', sort_patterns: ['HK', 'JP'] }])
    sortView.unmount()

    const onDupChange = vi.fn()
    const dupView = editor([{ type: 'deduplicate' }], onDupChange)
    fireEvent.click(dupView.getByLabelText('对不同配置但标签重名的节点自动加序号后缀（如 02、03）'))
    expect(onDupChange).toHaveBeenCalledWith([{ type: 'deduplicate', rename_duplicates: true }])
    dupView.unmount()

    const onDecChange = vi.fn()
    const decView = editor([{ type: 'decorate' }], onDecChange)
    fireEvent.click(decView.getByLabelText('UDP 转发'))
    fireEvent.click(screen.getByText('强制开启 UDP'))
    expect(onDecChange).toHaveBeenCalledWith([{ type: 'decorate', udp: true }])
  })
})
