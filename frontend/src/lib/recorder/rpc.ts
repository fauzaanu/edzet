import { Call, Events } from '../core/runtime'
import type {
  TakeActivityAnalysis, ExportEstimate, AutoTrimOptions, CameraKeyframe, Capabilities, CutsSpec, ExportJob, ExportProgressEvent,
  ExportRequest, ExtractFrameRequest, FrameExtractResult, MarkerInput, PermissionRequest, PermissionStatus, RecorderState, StartOptions,
  TakeDetail, TakeSummary,
} from './types'

type RecorderEvents = {
  'recorder:state': RecorderState
  'recorder:export_progress': ExportProgressEvent
}

declare global {
  interface Window {
    /** Supply just the methods needed by a standalone preview, before mounting. */
    __EDZET_RECORDER_MOCK__?: Partial<typeof recorderRpc> & {
      on?: <K extends keyof RecorderEvents>(name: K, listener: (data: RecorderEvents[K]) => void) => () => void
    }
  }
}

async function invoke<T>(name: keyof typeof recorderRpc, ...args: unknown[]): Promise<T> {
  const mock = typeof window !== 'undefined' ? window.__EDZET_RECORDER_MOCK__ : undefined
  if (mock) {
    const method = mock[name]
    if (!method) throw new Error(`Recorder preview does not implement ${name}.`)
    return Reflect.apply(method, mock, args)
  }
  return Call.ByName<T>('RecorderService', name, ...args)
}

export const recorderRpc = {
  GetState: () => invoke<RecorderState>('GetState'),
  GetCapabilities: () => invoke<Capabilities>('GetCapabilities'),
  CheckPermissions: () => invoke<PermissionStatus>('CheckPermissions'),
  RequestPermissions: (req: PermissionRequest) => invoke<PermissionStatus>('RequestPermissions', req),
  OpenScreenRecordingSettings: () => invoke<void>('OpenScreenRecordingSettings'),
  OpenPermissionSettings: (pane: 'screen' | 'microphone') => invoke<void>('OpenPermissionSettings', pane),
  StartRecording: (opts: StartOptions) => invoke<TakeSummary>('StartRecording', opts),
  PauseRecording: () => invoke<RecorderState>('PauseRecording'),
  ResumeRecording: () => invoke<RecorderState>('ResumeRecording'),
  StopRecording: () => invoke<TakeDetail>('StopRecording'),
  CancelRecording: () => invoke<void>('CancelRecording'),
  DropManualMarker: (label: string) => invoke<void>('DropManualMarker', label),
  SyncClock: () => invoke<number>('SyncClock'),
  IngestMarkers: (id: string, batch: MarkerInput[]) => invoke<void>('IngestMarkers', id, batch),
  ListTakes: () => invoke<TakeSummary[]>('ListTakes'),
  GetTake: (id: string) => invoke<TakeDetail>('GetTake', id),
  GetPreviewURL: (id: string) => invoke<string>('GetPreviewURL', id),
  SaveCuts: (id: string, cuts: CutsSpec) => invoke<CutsSpec>('SaveCuts', id, cuts),
  AnalyzeTakeActivity: (id: string) => invoke<TakeActivityAnalysis>('AnalyzeTakeActivity', id),
  EstimateExport: (req: ExportRequest) => invoke<ExportEstimate>('EstimateExport', req),
  AutoTrim: (id: string, opts: AutoTrimOptions) => invoke<CutsSpec>('AutoTrim', id, opts),
  GenerateCamera: (id: string, ratio: string, mode: string) => invoke<CameraKeyframe[]>('GenerateCamera', id, ratio, mode),
  StartExport: (req: ExportRequest) => invoke<ExportJob>('StartExport', req),
  CancelExport: (id: string) => invoke<void>('CancelExport', id),
  ExtractFrame: (req: ExtractFrameRequest) => invoke<FrameExtractResult>('ExtractFrame', req),
  DeleteTake: (id: string) => invoke<void>('DeleteTake', id),
  RevealFile: (path: string) => invoke<void>('RevealFile', path),
}

export function onRecorderEvent<K extends keyof RecorderEvents>(name: K, listener: (data: RecorderEvents[K]) => void) {
  const mock = typeof window !== 'undefined' ? window.__EDZET_RECORDER_MOCK__ : undefined
  if (mock) return mock.on?.(name, listener) ?? (() => {})
  return Events.On(name, event => {
    const payload = Array.isArray(event?.data) ? event.data[0] : event?.data
    if (payload) listener(payload as RecorderEvents[K])
  })
}
