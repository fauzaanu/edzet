export const VAULT_ASSET_DRAG = 'application/x-edzet-asset'

export type MediaKind = 'image' | 'video' | 'audio'

const extensions: Record<MediaKind, readonly string[]> = {
  image: ['png', 'jpg', 'jpeg', 'webp', 'gif', 'svg'],
  video: ['mp4', 'webm', 'mov', 'm4v'],
  audio: ['mp3', 'wav', 'm4a', 'ogg', 'flac', 'aac'],
}

export function mediaKind(name: string): MediaKind | undefined {
  const ext = /\.([a-z0-9]+)$/i.exec(name)?.[1].toLowerCase()
  if (ext) return (Object.keys(extensions) as MediaKind[]).find(kind => extensions[kind].includes(ext))
}

export function encodeMediaPath(path: string) {
  return path.split('/').map(part => encodeURIComponent(part).replaceAll('(', '%28').replaceAll(')', '%29')).join('/')
}

export function localMarkdownMedia(href: string) {
  let path: string
  try { path = decodeURIComponent(href) } catch { return }
  while (path.startsWith('./')) path = path.slice(2)
  if (/[\\:\u0000-\u001f\u007f]/u.test(path)) return
  const parts = path.split('/')
  if (parts.some(part => !part || part === '..' || part === '.')) return
  const name = parts.at(-1)!
  const kind = mediaKind(name)
  if (kind) return { kind, name, url: '/edzet-media/' + encodeMediaPath(path) }
}

export function mediaMarkdown(path: string) {
  const caption = (path.split('/').at(-1) ?? path).replace(/\.[^.]+$/, '').replace(/[\\[\]]/g, '\\$&')
  return `![${caption}](${encodeMediaPath(path)})`
}

export function readMediaBase64(file: File) {
  if (file.size > 16 * 1024 * 1024 || !mediaKind(file.name)) return Promise.reject(new Error('unsupported media file'))
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result).split(',', 2)[1])
    reader.onerror = () => reject(reader.error)
    reader.onabort = () => reject(new Error('media read cancelled'))
    reader.readAsDataURL(file)
  })
}
