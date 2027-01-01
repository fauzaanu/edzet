// Drag/drop and file-tree actions are initiated outside DockedFilePanel.
const boards = new Map<string, () => Promise<boolean>>()

export function registerDockedBoard(id: string, flush: () => Promise<boolean>) {
  boards.set(id, flush)
  return () => {
    if (boards.get(id) === flush) boards.delete(id)
  }
}

export async function flushDockedBoard(id: string) {
  const flush = boards.get(id)
  return !flush || (await flush() && boards.get(id) === flush)
}
