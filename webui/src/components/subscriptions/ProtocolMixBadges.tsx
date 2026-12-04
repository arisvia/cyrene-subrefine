import { type Component, For } from 'solid-js'
import { Badge } from 'cyrene-ui'
import { PROTOCOL_LABELS, PROTOCOL_TONES, type Protocol } from '@/types/domain'

export interface ProtocolMixBadgesProps {
  mix: ReadonlyArray<readonly [string, number]>
}

export const ProtocolMixBadges: Component<ProtocolMixBadgesProps> = props => (
  <For each={props.mix}>
    {([proto, count]) => (
      <Badge tone={PROTOCOL_TONES[proto as Protocol] ?? 'gray'}>
        {PROTOCOL_LABELS[proto as Protocol] ?? proto} · {count}
      </Badge>
    )}
  </For>
)
