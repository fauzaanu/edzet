import { diffLines } from 'diff'

export function reviewDiff(original: string, replacement: string) {
  return diffLines(original, replacement, { timeout: 80 }) ?? [
    { value: original, added: false, removed: true },
    { value: replacement, added: true, removed: false },
  ]
}
