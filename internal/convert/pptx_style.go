package convert

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"edzet/internal/presentations"
)

var pptFont = regexp.MustCompile(`^[\p{L}\p{M}\p{N} ._-]{1,128}$`)

func isHex6(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := 0; i < 6; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func (p pptPage) color(fill *wordNode) string {
	if fill == nil {
		return ""
	}
	if scheme := fill.val("schemeClr"); scheme != "" {
		if p.master != nil && p.master.clrMap != nil {
			if mapped := p.master.clrMap[scheme]; mapped != "" {
				scheme = mapped
			}
		} else if p.master != nil {
			if mapped := p.master.root.child("clrMap").attr(scheme); mapped != "" {
				scheme = mapped
			}
		}
		if p.themePart != nil && p.themePart.clrScheme != nil {
			return p.themePart.clrScheme[scheme]
		}
		fill = p.theme.child("clrScheme").child(scheme)
	}
	value := fill.val("srgbClr")
	if value == "" {
		value = fill.child("sysClr").attr("lastClr")
	}
	if isHex6(value) {
		return "#" + value
	}
	return ""
}

func (p pptPage) font(run *wordNode, thaana bool) string {
	if run == nil {
		return ""
	}
	latin := run.child("latin").attr("typeface")
	if thaana {
		if cs := run.child("cs").attr("typeface"); cs != "" {
			latin = cs
		}
	}
	if strings.HasPrefix(latin, "+mj-") || strings.HasPrefix(latin, "+mn-") {
		isMajor := strings.HasPrefix(latin, "+mj-")
		if p.themePart != nil && (p.themePart.majorLatin != "" || p.themePart.minorLatin != "" || p.themePart.majorThaana != "" || p.themePart.minorThaana != "") {
			if isMajor {
				if thaana && p.themePart.majorThaana != "" {
					latin = p.themePart.majorThaana
				} else {
					latin = p.themePart.majorLatin
				}
			} else {
				if thaana && p.themePart.minorThaana != "" {
					latin = p.themePart.minorThaana
				} else {
					latin = p.themePart.minorLatin
				}
			}
		} else {
			family := "minorFont"
			if isMajor {
				family = "majorFont"
			}
			fonts := p.theme.child("fontScheme").child(family)
			latin = fonts.child("latin").attr("typeface")
			if thaana && fonts != nil {
				for _, f := range fonts.children {
					if f.attr("script") == "Thaa" {
						latin = f.attr("typeface")
						break
					}
				}
			}
		}
	}
	if latin != "" && pptFont.MatchString(latin) {
		return latin
	}
	return ""
}

// A native text box has one style. Apply inherited paragraph defaults
// first and let the first run override only the properties it specifies.
func (p pptPage) style(text string, parent pptTransform, shape, layout, master, ph *wordNode) *presentations.Style {
	body := shape.child("txBody")
	para := body.child("p")
	props := para.child("pPr")
	level := fmt.Sprintf("lvl%dpPr", 1+nonnegative(props.attr("lvl"), 0, 8))
	role := "otherStyle"
	if ph != nil {
		role = pptType(ph) + "Style"
	}
	st := &presentations.Style{}
	thaana := presentations.HasThaana(text)
	apply := func(run *wordNode) {
		if size := nonnegative(run.attr("sz"), 0, 400000); size > 0 {
			// DrawingML uses hundredths of a point, with 12,700 EMU per point.
			st.FontSize = math.Min(2000, float64(size)*127*parent.sy)
		}
		if b := run.attr("b"); b != "" {
			st.Bold = !pptFalse(b)
		}
		if i := run.attr("i"); i != "" {
			st.Italic = !pptFalse(i)
		}
		if font := p.font(run, thaana); font != "" {
			st.FontFamily = font
		}
		if color := p.color(run.child("solidFill")); color != "" {
			st.Color = color
		}
	}
	var txStyles *wordNode
	if p.master != nil {
		txStyles = p.master.txStyles
		if txStyles == nil {
			txStyles = p.master.root.child("txStyles")
		}
	}
	var align string
	for _, pp := range []*wordNode{
		txStyles.child(role).child(level),
		master.child("txBody").child("lstStyle").child(level),
		layout.child("txBody").child("lstStyle").child(level),
		body.child("lstStyle").child(level), props,
	} {
		if a := pp.attr("algn"); a != "" {
			align = a
		}
		apply(pp.child("defRPr"))
	}
	apply(para.child("r").child("rPr"))
	switch align {
	case "ctr":
		st.Align = "center"
	case "just", "dist":
		st.Align = "justify"
	case "l", "r":
		st.Align = "start"
		if (align == "r") != presentations.IsRTL(text) {
			st.Align = "end"
		}
	}
	return st
}

// Impress often exports a tightly fitted, unwrapped single line. Leave
// room for the canvas renderer's .35em padding and font substitution,
// preserving the authored text anchor. Keep larger layout boxes intact.
func pptFitText(el *presentations.Element, shape *wordNode) {
	size := el.Style.FontSize
	if size == 0 || el.H > 1.9*size || strings.Contains(el.Text, "\n") || shape.child("txBody").child("bodyPr").attr("wrap") != "none" {
		return
	}
	extra := .2 * el.W
	if el.Style.Align == "center" {
		el.X -= extra / 2
	} else if (el.Style.Align == "end") != presentations.IsRTL(el.Text) {
		el.X -= extra
	}
	el.X -= .35 * size
	el.W += .7*size + extra
	el.H = math.Max(el.H, 1.9*size)
}
