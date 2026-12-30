import type { Component } from 'svelte'

export type Choice<T extends string = string> = {
  id: T
  label: string
  title?: string
  disabled?: boolean
  icon?: Component<{ size?: number; strokeWidth?: number; 'aria-hidden'?: 'true' }>
  separatorBefore?: boolean
}

export type Tone = 'neutral' | 'accent' | 'success' | 'warning' | 'danger'
