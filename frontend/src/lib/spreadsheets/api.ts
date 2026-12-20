// The spreadsheet desktop service, wrapped for the grid.
import * as Service from '../../../bindings/edzet/internal/desktop/spreadsheetservice'
import type { Workbook } from './workbook'

export const listSpreadsheets = (projectID = '') => Service.ListSpreadsheets(projectID).then(items => items ?? [])
export const createSpreadsheet = (request: { title: string; folderId?: string; sheetName?: string; rtl?: boolean }) =>
  Service.CreateSpreadsheet(request as Parameters<typeof Service.CreateSpreadsheet>[0])
export const getWorkbook = (id: string) => Service.GetWorkbook(id)
export const saveWorkbook = (id: string, version: number, workbook: Workbook) => Service.SaveWorkbook(id, version, workbook)
export const exportSpreadsheet = (id: string, format: 'csv' | 'tsv' | 'xlsx', sheet: string) => Service.ExportSpreadsheet(id, format, sheet)
export const importSpreadsheet = (folderID: string, filename: string, dataBase64: string) => Service.ImportSpreadsheet(folderID, filename, dataBase64)
export const exportChart = (id: string, sheet: string, chartId: string, format: 'svg' | 'png' | 'pdf' = 'svg') => Service.ExportChart({ id, sheet, chartId, format })
export const getScriptRuntimeStatus = () => Service.GetScriptRuntimeStatus()
export const installScriptRuntime = (runtimeID: string) => Service.InstallScriptRuntime(runtimeID)
export const removeScriptRuntime = (runtimeID: string) => Service.RemoveScriptRuntime(runtimeID)
export const installScriptLibrary = (runtimeID: string, libraryID: string) => Service.InstallScriptLibrary(runtimeID, libraryID)
export const installCustomScriptLibrary = (runtimeID: string, packageSpec: string, approved: boolean) =>
  Service.InstallCustomScriptLibrary(runtimeID, packageSpec, approved)
export const removeScriptLibrary = (runtimeID: string, libraryID: string) => Service.RemoveScriptLibrary(runtimeID, libraryID)
export const getWorkbookScriptTrust = (docID: string) => Service.GetWorkbookScriptTrust(docID)
export const setWorkbookScriptTrust = (docID: string, trusted: boolean) => Service.SetWorkbookScriptTrust(docID, trusted)
export const evaluateWorkbookScripts = (docID: string, workbook: Workbook | null) => Service.EvaluateWorkbookScripts(docID, workbook)
