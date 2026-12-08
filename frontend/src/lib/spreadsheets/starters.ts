// The starter workbooks on the Spreadsheets Home. Each fills the first sheet
// of a newly created workbook with headings, sample rows and formulas.
import { cellRef } from './refs'
import { normalizeWorkbook, type Workbook } from './workbook'

export interface SheetStarter {
  id: string
  name: string
  /** Tooltip saying what the starter creates. */
  hint: string
  /** Title of the new spreadsheet. */
  title: string
  sheetName?: string
  /** Column A on the right, for Dhivehi. */
  rtl?: boolean
  blank?: boolean
  /** Rows of the first sheet, from A1. The first row is the heading row. */
  rows?: string[][]
}

export const SHEET_STARTERS: SheetStarter[] = [
  { id: 'blank', name: 'Blank sheet', hint: 'Create an empty spreadsheet', title: 'Untitled spreadsheet', blank: true },
  { id: 'rtl', name: 'Right to left', hint: 'Create an empty sheet with column A on the right, for Dhivehi', title: 'Untitled spreadsheet', rtl: true, rows: [] },
  {
    id: 'budget', name: 'Budget', hint: 'Create a budget with planned and actual amounts and totals', title: 'Budget', sheetName: 'Budget',
    rows: [
      ['Item', 'Planned', 'Actual', 'Difference'],
      ['Rent', '1200', '1200', '=B2-C2'],
      ['Food', '450', '480', '=B3-C3'],
      ['Transport', '150', '120', '=B4-C4'],
      ['Utilities', '200', '', '=B5-C5'],
      ['Other', '100', '', '=B6-C6'],
      ['Total', '=SUM(B2:B6)', '=SUM(C2:C6)', '=B7-C7'],
    ],
  },
  {
    id: 'tracker', name: 'Project tracker', hint: 'Create a task list with owner, status and due date', title: 'Project tracker', sheetName: 'Tasks',
    rows: [
      ['Task', 'Owner', 'Status', 'Due'],
      ['Agree the scope', '', 'Done', ''],
      ['First draft', '', 'In progress', ''],
      ['Review', '', 'Not started', ''],
      ['Publish', '', 'Not started', ''],
    ],
  },
]

/** The starter's rows as a cell map, the way a sheet stores them. */
export function starterCells(starter: SheetStarter): Record<string, string> {
  const cells: Record<string, string> = {}
  starter.rows?.forEach((row, r) => row.forEach((value, col) => {
    if (value) cells[cellRef({ row: r, col })] = value
  }))
  return cells
}

/** Fills the first sheet of a new workbook: cells, a bold frozen heading row and a bold totals label. Returns false when the starter adds nothing. */
export function applyStarter(workbook: Workbook, starter: SheetStarter): boolean {
  const rows = starter.rows ?? []
  if (!rows.length) return false
  const sheet = normalizeWorkbook(workbook).sheets![0]!
  sheet.cells = { ...sheet.cells, ...starterCells(starter) }
  const styles = { ...sheet.styles }
  rows[0].forEach((_, col) => { styles[cellRef({ row: 0, col })] = { bold: true } })
  rows.forEach((row, r) => { if (row[0] === 'Total') styles[cellRef({ row: r, col: 0 })] = { bold: true } })
  sheet.styles = styles
  sheet.freeze = { rows: 1, cols: 0 }
  return true
}
