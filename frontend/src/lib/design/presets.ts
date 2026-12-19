import sizes from '../../../../internal/design/presets.json'
import zones from '../../../../internal/design/zones.json'
export { sizes, zones }
export const names: Record<keyof typeof sizes, string> = {
  'ig-square': 'Instagram square',
  'ig-portrait': 'Instagram portrait',
  'ig-story': 'Instagram story',
  'fb-post': 'Facebook post',
  'landscape-16-9': 'Landscape 16∶9',
}
