package export

import (
	"encoding/xml"
	"errors"
	"strings"

	"edzet/internal/docmodel"
)

// MathML (from Temml, the renderer every surface shares) is converted to
// Office Math (OMML). An element without an OMML mapping makes the whole
// formula fall back to its TeX source, with a warning.

type mathNode struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Children []mathNode `xml:",any"`
	Text     string     `xml:",chardata"`
}

func (n mathNode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

var errUnsupportedMath = errors.New("unsupported MathML")

func (w *docxWriter) omml(tex string, display bool, c inlineCtx) string {
	// fallback writes the TeX source as code-styled runs into the current
	// paragraph and returns "" for the caller to append.
	fallback := func(reason string) string {
		w.warn(docmodel.WarnDocxFallback, "a formula is kept as TeX in Word ("+reason+"): "+truncateRunes(tex, 40))
		cc := c
		cc.code = true
		direct, full := w.runProps(cc)
		w.textRuns(tex, direct, full, cc)
		return ""
	}
	markup, err := docmodel.RenderMath(tex, display)
	if err != nil {
		return fallback("it could not be rendered")
	}
	var root mathNode
	if err := xml.Unmarshal([]byte(markup), &root); err != nil {
		return fallback("its MathML could not be read")
	}
	inner, err := ommlChildren(root.Children)
	if err != nil {
		return fallback("it uses " + err.Error())
	}
	math := `<m:oMath>` + inner + `</m:oMath>`
	if display {
		return `<m:oMathPara>` + math + `</m:oMathPara>`
	}
	return math
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func ommlChildren(nodes []mathNode) (string, error) {
	var out strings.Builder
	for _, n := range nodes {
		s, err := ommlNode(n)
		if err != nil {
			return "", err
		}
		out.WriteString(s)
	}
	return out.String(), nil
}

func ommlRun(text string, plain bool) string {
	if text == "" {
		return ""
	}
	rpr := ""
	if plain {
		rpr = `<m:rPr><m:sty m:val="p"/></m:rPr>`
	}
	return `<m:r>` + rpr + `<m:t xml:space="preserve">` + xs(text) + `</m:t></m:r>`
}

// arg wraps a node as an OMML argument (m:e, m:num, m:sup ...).
func ommlArg(tag string, n mathNode) (string, error) {
	inner, err := ommlNode(n)
	if err != nil {
		return "", err
	}
	return `<` + tag + `>` + inner + `</` + tag + `>`, nil
}

var naryOps = map[string]bool{"∑": true, "∏": true, "∫": true, "∬": true, "∭": true, "∮": true, "⋃": true, "⋂": true, "∐": true}

func naryChar(n mathNode) (string, bool) {
	if n.XMLName.Local == "mo" {
		t := strings.TrimSpace(n.Text)
		return t, naryOps[t]
	}
	return "", false
}

func ommlNode(n mathNode) (string, error) {
	kids := elementChildren(n.Children)
	switch n.XMLName.Local {
	case "math", "mrow", "mstyle", "mpadded", "mphantom", "menclose", "merror":
		return ommlChildren(kids)
	case "semantics":
		if len(kids) > 0 {
			return ommlNode(kids[0])
		}
		return "", nil
	case "annotation", "annotation-xml", "mspace", "none", "mprescripts":
		return "", nil
	case "mi":
		t := strings.TrimSpace(n.Text)
		return ommlRun(t, len([]rune(t)) > 1 || n.attr("mathvariant") == "normal"), nil
	case "mn", "mo", "ms":
		return ommlRun(strings.TrimSpace(n.Text), true), nil
	case "mtext":
		return ommlRun(n.Text, true), nil
	case "mfrac":
		if len(kids) != 2 {
			return "", errors.New("a malformed fraction")
		}
		num, err := ommlArg("m:num", kids[0])
		if err != nil {
			return "", err
		}
		den, err := ommlArg("m:den", kids[1])
		if err != nil {
			return "", err
		}
		pr := ""
		if n.attr("linethickness") == "0" || n.attr("linethickness") == "0px" {
			pr = `<m:fPr><m:type m:val="noBar"/></m:fPr>`
		}
		return `<m:f>` + pr + num + den + `</m:f>`, nil
	case "msqrt":
		inner, err := ommlChildren(kids)
		if err != nil {
			return "", err
		}
		return `<m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e>` + inner + `</m:e></m:rad>`, nil
	case "mroot":
		if len(kids) != 2 {
			return "", errors.New("a malformed root")
		}
		e, err := ommlArg("m:e", kids[0])
		if err != nil {
			return "", err
		}
		deg, err := ommlArg("m:deg", kids[1])
		if err != nil {
			return "", err
		}
		return `<m:rad>` + deg + e + `</m:rad>`, nil
	case "msup", "msub", "msubsup":
		if len(kids) < 2 {
			return "", errors.New("a malformed script")
		}
		if ch, ok := naryChar(kids[0]); ok {
			return ommlNary(ch, n.XMLName.Local, kids[1:], "")
		}
		e, err := ommlArg("m:e", kids[0])
		if err != nil {
			return "", err
		}
		switch n.XMLName.Local {
		case "msup":
			sup, err := ommlArg("m:sup", kids[1])
			if err != nil {
				return "", err
			}
			return `<m:sSup>` + e + sup + `</m:sSup>`, nil
		case "msub":
			sub, err := ommlArg("m:sub", kids[1])
			if err != nil {
				return "", err
			}
			return `<m:sSub>` + e + sub + `</m:sSub>`, nil
		default:
			if len(kids) != 3 {
				return "", errors.New("a malformed script")
			}
			sub, err := ommlArg("m:sub", kids[1])
			if err != nil {
				return "", err
			}
			sup, err := ommlArg("m:sup", kids[2])
			if err != nil {
				return "", err
			}
			return `<m:sSubSup>` + e + sub + sup + `</m:sSubSup>`, nil
		}
	case "munder", "mover", "munderover":
		if len(kids) < 2 {
			return "", errors.New("a malformed limit")
		}
		if ch, ok := naryChar(kids[0]); ok {
			kind := map[string]string{"munder": "msub", "mover": "msup", "munderover": "msubsup"}[n.XMLName.Local]
			return ommlNary(ch, kind, kids[1:], "undOvr")
		}
		if n.XMLName.Local == "mover" && kids[1].XMLName.Local == "mo" && len([]rune(strings.TrimSpace(kids[1].Text))) == 1 {
			e, err := ommlArg("m:e", kids[0])
			if err != nil {
				return "", err
			}
			return `<m:acc><m:accPr><m:chr m:val="` + xs(strings.TrimSpace(kids[1].Text)) + `"/></m:accPr>` + e + `</m:acc>`, nil
		}
		e, err := ommlArg("m:e", kids[0])
		if err != nil {
			return "", err
		}
		switch n.XMLName.Local {
		case "munder":
			lim, err := ommlArg("m:lim", kids[1])
			if err != nil {
				return "", err
			}
			return `<m:limLow>` + e + lim + `</m:limLow>`, nil
		case "mover":
			lim, err := ommlArg("m:lim", kids[1])
			if err != nil {
				return "", err
			}
			return `<m:limUpp>` + e + lim + `</m:limUpp>`, nil
		default:
			if len(kids) != 3 {
				return "", errors.New("a malformed limit")
			}
			low, err := ommlArg("m:lim", kids[1])
			if err != nil {
				return "", err
			}
			upp, err := ommlArg("m:lim", kids[2])
			if err != nil {
				return "", err
			}
			return `<m:limUpp><m:e><m:limLow>` + e + low + `</m:limLow></m:e>` + upp + `</m:limUpp>`, nil
		}
	case "mtable":
		var out strings.Builder
		out.WriteString(`<m:m>`)
		for _, row := range kids {
			if row.XMLName.Local != "mtr" && row.XMLName.Local != "mlabeledtr" {
				return "", errors.New("a malformed table")
			}
			out.WriteString(`<m:mr>`)
			for _, cell := range elementChildren(row.Children) {
				inner, err := ommlChildren(elementChildren(cell.Children))
				if err != nil {
					return "", err
				}
				out.WriteString(`<m:e>` + inner + `</m:e>`)
			}
			out.WriteString(`</m:mr>`)
		}
		out.WriteString(`</m:m>`)
		return out.String(), nil
	}
	return "", errors.New("<" + n.XMLName.Local + ">")
}

// ommlNary writes a large operator (sum, integral) with its limits.
func ommlNary(ch, kind string, limits []mathNode, limLoc string) (string, error) {
	pr := `<m:naryPr><m:chr m:val="` + xs(ch) + `"/>`
	if limLoc != "" {
		pr += `<m:limLoc m:val="` + limLoc + `"/>`
	}
	sub, sup := `<m:sub/>`, `<m:sup/>`
	var err error
	switch kind {
	case "msub":
		sub, err = ommlArg("m:sub", limits[0])
		pr += `<m:supHide m:val="1"/>`
	case "msup":
		sup, err = ommlArg("m:sup", limits[0])
		pr += `<m:subHide m:val="1"/>`
	default:
		if len(limits) < 2 {
			return "", errors.New("a malformed operator")
		}
		sub, err = ommlArg("m:sub", limits[0])
		if err == nil {
			sup, err = ommlArg("m:sup", limits[1])
		}
	}
	if err != nil {
		return "", err
	}
	pr += `</m:naryPr>`
	return `<m:nary>` + pr + sub + sup + `<m:e/></m:nary>`, nil
}

func elementChildren(nodes []mathNode) []mathNode {
	out := nodes[:0:0]
	for _, n := range nodes {
		if n.XMLName.Local != "" {
			out = append(out, n)
		}
	}
	return out
}
