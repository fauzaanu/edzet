import { mount } from 'svelte'
import '../src/app.css'
import '$lib/ui/controls.css'
import CatalogApp from './CatalogApp.svelte'

mount(CatalogApp, { target: document.getElementById('app')! })
