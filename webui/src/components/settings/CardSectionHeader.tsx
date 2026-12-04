import type { Component, JSX } from 'solid-js'

export interface CardSectionHeaderProps {
  icon: JSX.Element
  title: string
  subtitle: string
  badge: JSX.Element
}

export const CardSectionHeader: Component<CardSectionHeaderProps> = props => (
  <div class="flex flex-wrap items-center justify-between gap-3 border-b border-subtle/50 pb-3">
    <div class="flex items-center gap-2.5">
      {props.icon}
      <div>
        <h3 class="text-sm font-semibold text-foreground">{props.title}</h3>
        <p class="text-xs text-muted">{props.subtitle}</p>
      </div>
    </div>
    {props.badge}
  </div>
)
