// Pure rules for the update UI, shared by its views and headless tests.
import type { Status } from '../api/updates'

export type UpdatePhase = 'idle' | 'checking' | 'available' | 'up_to_date' | 'downloading' | 'verifying' | 'ready_to_restart' | 'error'

export const phaseOf = (status: Status | null) => (status?.state || 'idle') as UpdatePhase
export const installing = (status: Status | null) => ['downloading', 'verifying'].includes(phaseOf(status))

/** The version an update would bring, when one is known. */
export function offered(status: Status | null) {
  return status?.lastCheck?.updateAvailable ? status.lastCheck.latestVersion : ''
}

/** Whether the masthead shows the update button. A running or finished install
 *  always shows; an offer stays hidden once postponed or skipped. */
export function showTrigger(status: Status | null, skipped: string, postponed: string) {
  if (installing(status) || phaseOf(status) === 'ready_to_restart') return true
  const version = offered(status)
  return !!version && version !== skipped && version !== postponed
}

export const canInstall = (status: Status | null) =>
  !!status?.installable && !!offered(status) && !!status.lastCheck?.assetName && ['available', 'error'].includes(phaseOf(status))

export function megabytes(bytes: number) {
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
}

export const progressText = (status: Status) =>
  `${megabytes(status.progress.downloadedBytes)} / ${megabytes(status.progress.totalBytes)}`

export function statusText(status: Status | null) {
  switch (phaseOf(status)) {
    case 'checking': return 'Checking for updates…'
    case 'available': return `Version ${offered(status)} is available.`
    case 'up_to_date': return 'Edzet is up to date.'
    case 'downloading': return `Downloading version ${offered(status)}…`
    case 'verifying': return 'Verifying and installing…'
    case 'ready_to_restart': return `Version ${offered(status)} is installed. Restart to finish update.`
    case 'error': return status?.error || 'The update failed.'
    default: return 'Not checked yet.'
  }
}

/** Why an available update cannot be installed from inside the app. */
export function blockedNote(status: Status | null) {
  if (!offered(status) || installing(status) || phaseOf(status) === 'ready_to_restart') return ''
  if (!status?.installable) return status?.installNote ?? ''
  return status.lastCheck?.assetName ? '' : 'This release has no download for this computer.'
}
