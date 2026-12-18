import { mount, unmount, flushSync } from 'svelte'
import View from './Bench.svelte'

export function start(target, kind, data) {
  const component = mount(View, { target, props: { kind, initial: data } })
  flushSync()
  return {
    edit(next) { flushSync(() => component.edit(next)) },
    dispose() { return unmount(component) },
  }
}
