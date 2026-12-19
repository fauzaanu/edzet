package design

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"

	"edzet/internal/design/icons"
	"edzet/internal/fonts"
	"edzet/internal/vault"
)

//go:embed draw.js
var renderer string

// RenderHTML embeds only trusted code and data URLs. encoding/json escapes
// closing tags in user-authored text. A CSP denies network and local file loads.
func RenderHTML(s Scene, disk *vault.Disk, format string, scale int, transparent, zones bool) ([]byte, error) {
	return RenderHTMLSized(s, disk, format, scale, transparent, zones, 0)
}

func ValidateRender(s Scene, format string, scale int) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if !one(format, "png", "jpeg", "webp") || scale < 1 || scale > 3 || s.Artboard.Width*s.Artboard.Height*float64(scale*scale) > 48000000 {
		return fmt.Errorf("invalid format or export size (maximum 48 megapixels)")
	}
	return nil
}

func RenderHTMLSized(s Scene, disk *vault.Disk, format string, scale int, transparent, zones bool, maxSide int) ([]byte, error) {
	if err := ValidateRender(s, format, scale); err != nil {
		return nil, err
	}
	renderScale := float64(scale)
	if maxSide > 0 {
		renderScale = min(renderScale, float64(maxSide)/max(s.Artboard.Width, s.Artboard.Height))
	}
	assets := map[string]string{}
	budget := int64(64 << 20)
	for _, src := range s.AssetPaths() {
		if disk == nil {
			return nil, fmt.Errorf("missing vault")
		}
		_, err := vault.MediaName(src)
		if err != nil {
			return nil, err
		}
		f, m, err := disk.OpenMedia(src)
		if err != nil {
			return nil, fmt.Errorf("cannot load %s", src)
		}
		data, err := io.ReadAll(io.LimitReader(f, budget+1))
		f.Close()
		budget -= int64(len(data))
		if err != nil || budget < 0 {
			return nil, fmt.Errorf("design assets exceeded the read limit")
		}
		assets[src] = "data:" + m.MIME + ";base64," + base64.StdEncoding.EncodeToString(data)
	}
	config, err := json.Marshal(map[string]any{"scene": s, "assets": assets, "scale": renderScale, "transparent": transparent && format != "jpeg", "zones": zones, "format": format})
	if err != nil {
		return nil, err
	}
	html := `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; font-src data:; img-src data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'"><style>body{margin:0}` + fonts.DocumentCSS() + `</style></head><body><canvas></canvas><script type="application/json" id="config">` + string(config) + `</script><script type="module">
 ` + renderer + `
 const options=JSON.parse(document.getElementById('config').textContent)
 document.getElementById('config').remove()
 const canvas=document.querySelector('canvas')
 const images=new Map()
 // Image load participates in the document load barrier. decode() may
 // finish after virtual time expires in a headless tab.
 await Promise.all([loadFonts(options.scene),...Object.entries(options.assets).map(([src,url])=>new Promise((resolve,reject)=>{
   const img=new Image()
   img.onload=()=>{images.set(src,img);resolve()}
   img.onerror=reject
   img.src=url
 }))])
 paint(canvas,options.scene,images,` + icons.JSON() + `,` + string(zoneData) + `,options)
 const url=canvas.toDataURL('image/'+options.format,.95)
 document.body.replaceChildren(Object.assign(document.createElement('output'),{textContent:url}))
 document.querySelector('style').remove()
 </script></body></html>`
	return []byte(html), nil
}
