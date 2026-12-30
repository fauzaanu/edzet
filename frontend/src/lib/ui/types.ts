export type Choice<T extends string = string> = {
  id: T
  label: string
  title?: string
  disabled?: boolean
}

export type Tone = 'neutral' | 'accent' | 'success' | 'warning' | 'danger'
