// Must stay first: stores read localStorage as soon as they are imported.
import './lib/legacyStorage'
import { mount } from 'svelte'
import App from './App.svelte'
import './app.css'

mount(App, { target: document.getElementById('app')! })
