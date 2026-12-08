import { errorMessage } from '../api/errors'
import { updateService } from '../api/updates'
import { editor } from '../stores/editor.svelte'
import { Updates } from './store.svelte'

export const updates = new Updates(updateService, {
  beforeRestart: () => editor.flush(),
  message: errorMessage,
})
