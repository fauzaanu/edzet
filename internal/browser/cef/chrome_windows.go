package cef

import (
	"math"

	"edzet/internal/browser"
	"golang.org/x/sys/windows"
)

var (
	gdi32Chrome      = windows.NewLazySystemDLL("gdi32.dll")
	newRegion        = gdi32Chrome.NewProc("CreateRectRgn")
	newRoundedRegion = gdi32Chrome.NewProc("CreateRoundRectRgn")
	subtractRegion   = gdi32Chrome.NewProc("CombineRgn")
	freeRegion       = gdi32Chrome.NewProc("DeleteObject")
	setHostRegion    = user32.NewProc("SetWindowRgn")
)

// The controller is a child of this HWND. Window regions apply to both
// painting and input, including descendant windows of the WebView2 renderer.
func clipHost(host uintptr, b browser.ViewportRect) error {
	var region uintptr
	scale := b.DeviceScaleFactor
	if scale <= 0 {
		scale = 1
	}
	px := func(v float64) uintptr { return uintptr(int32(math.Round(v * scale))) }
	defer func() {
		if region != 0 {
			freeRegion.Call(region)
		}
	}()
	for _, c := range b.Chrome {
		if c[2] <= 0 || c[3] <= 0 {
			continue
		}
		if region == 0 {
			r := pixels(b)
			var err error
			region, _, err = newRegion.Call(0, 0, uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top))
			if region == 0 {
				return err
			}
		}
		d := px(2 * c[4])
		cut, _, err := newRoundedRegion.Call(px(c[0]), px(c[1]), px(c[0]+c[2])+1, px(c[1]+c[3])+1, d, d)
		if cut == 0 {
			return err
		}
		ok, _, err := subtractRegion.Call(region, region, cut, 4) // RGN_DIFF
		freeRegion.Call(cut)
		if ok == 0 {
			return err
		}
	}
	ok, _, err := setHostRegion.Call(host, region, 1)
	if ok == 0 {
		return err
	}
	region = 0 // ownership transferred to the system
	return nil
}
