import { Browser, Events } from '@wailsio/runtime'
import { UpdateService } from '../../../bindings/edzet/internal/desktop'
import type { CheckResult, Progress, Status } from '../../../bindings/edzet/internal/updater/models'

export type { CheckResult, Progress, Status }

export const updateService = {
  status: () => UpdateService.GetUpdateStatus(),
  check: () => UpdateService.CheckForUpdates(),
  install: () => UpdateService.DownloadAndInstallUpdate(),
  cancel: () => UpdateService.CancelUpdateDownload(),
  restart: () => UpdateService.RestartToApplyUpdate(),
  onProgress: (listener: (progress: Progress) => void) =>
    Events.On('updater:progress', event => listener(event.data as Progress)),
  openURL: (url: string) => Browser.OpenURL(url),
}
