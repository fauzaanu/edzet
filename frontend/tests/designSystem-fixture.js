import { mount } from 'svelte'
import Catalog from './DesignSystem.svelte'
import '../src/app.css'
import '../src/lib/ui/controls.css'

mount(Catalog, { target: document.querySelector('#app') })
