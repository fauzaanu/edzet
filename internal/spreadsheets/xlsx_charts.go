package spreadsheets

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

const (
	nsChart         = "http://schemas.openxmlformats.org/drawingml/2006/chart"
	nsDrawing       = "http://schemas.openxmlformats.org/drawingml/2006/main"
	nsSheetDrawing  = "http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing"
	maxXLSXCharts   = 512
	maxChartXML     = 16 << 20
	xlsxAnchorKey   = "xlsx_anchor"
	xlsxStyleKey    = "xlsx_style"
	chartNamePrefix = "Edzet chart "
	comboNamePrefix = "Edzet combo "
)

// XLSXReport records chart conversion losses separately from cell fidelity.
// Callers using the strict ReadXLSX and WriteXLSX APIs fail on any loss.
type XLSXReport struct {
	Sparklines int        `json:"sparklines"`
	Charts     int        `json:"charts"`
	Losses     []XLSXLoss `json:"losses"`
}

type XLSXLoss struct {
	Sheet   string `json:"sheet"`
	ChartID string `json:"chartId"`
	Code    string `json:"code"`
	Detail  string `json:"detail"`
}

func (r *XLSXReport) loss(sheet, chart, code, detail string) {
	r.Losses = append(r.Losses, XLSXLoss{sheet, chart, code, detail})
}

func (r XLSXReport) strict() error {
	if len(r.Losses) == 0 {
		return nil
	}
	first := r.Losses[0]
	return fmt.Errorf("XLSX conversion would lose chart information on %q (%s): %s. Review the conversion report before continuing", first.Sheet, first.Code, first.Detail)
}

type xlsxMarker struct {
	Col    int `xml:"col"`
	ColOff int `xml:"colOff"`
	Row    int `xml:"row"`
	RowOff int `xml:"rowOff"`
}

type xlsxExtent struct {
	CX int `xml:"cx,attr"`
	CY int `xml:"cy,attr"`
}

type xlsxAnchor struct {
	From   xlsxMarker  `xml:"from"`
	To     *xlsxMarker `xml:"to" json:",omitempty"`
	Ext    *xlsxExtent `xml:"ext" json:",omitempty"`
	EditAs string      `xml:"editAs,attr" json:",omitempty"`
	Frame  struct {
		NonVisual struct {
			Name        string `xml:"name,attr"`
			Description string `xml:"descr,attr"`
		} `xml:"nvGraphicFramePr>cNvPr"`
		Chart *struct {
			ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"graphic>graphicData>chart"`
	} `xml:"graphicFrame" json:"-"`
}

func (m xlsxMarker) valid() bool {
	return m.Row >= 0 && m.Row < MaxRows && m.Col >= 0 && m.Col < MaxColumns && m.ColOff >= 0 && m.ColOff <= 1<<31 && m.RowOff >= 0 && m.RowOff <= 1<<31
}

func (a xlsxAnchor) valid() bool {
	if !a.From.valid() {
		return false
	}
	if a.Ext != nil {
		return a.To == nil && a.EditAs == "" && a.Ext.CX > 0 && a.Ext.CY > 0 && a.Ext.CX <= 1<<34 && a.Ext.CY <= 1<<34
	}
	if a.To == nil || !a.To.valid() {
		return false
	}
	switch a.EditAs {
	case "", "oneCell", "twoCell", "absolute":
	default:
		return false
	}
	return (a.To.Col > a.From.Col || a.To.Col == a.From.Col && a.To.ColOff > a.From.ColOff) &&
		(a.To.Row > a.From.Row || a.To.Row == a.From.Row && a.To.RowOff > a.From.RowOff)
}

func chartAnchor(c Chart, index int) (xlsxAnchor, error) {
	a := xlsxAnchor{From: xlsxMarker{Col: 4, Row: index * 18}, Ext: &xlsxExtent{CX: 480 * 9525, CY: 288 * 9525}}
	if v, ok := c.Extra[xlsxAnchorKey]; ok {
		var parsed xlsxAnchor
		raw, ok := v.(string)
		if !ok || len(raw) > 2048 || json.Unmarshal([]byte(raw), &parsed) != nil || !parsed.valid() {
			return a, fmt.Errorf("invalid XLSX drawing anchor")
		}
		a = parsed
	}
	return a, nil
}

func (m xlsxMarker) write(out *strings.Builder, name string) {
	fmt.Fprintf(out, `<xdr:%s><xdr:col>%d</xdr:col><xdr:colOff>%d</xdr:colOff><xdr:row>%d</xdr:row><xdr:rowOff>%d</xdr:rowOff></xdr:%s>`, name, m.Col, m.ColOff, m.Row, m.RowOff, name)
}

func (a xlsxAnchor) write(out *strings.Builder, chart Chart, number int) {
	element := "oneCellAnchor"
	if a.To != nil {
		element = "twoCellAnchor"
	}
	out.WriteString("<xdr:" + element)
	if a.EditAs != "" {
		fmt.Fprintf(out, ` editAs="%s"`, a.EditAs)
	}
	out.WriteString(">")
	a.From.write(out, "from")
	if a.To != nil {
		a.To.write(out, "to")
	} else {
		fmt.Fprintf(out, `<xdr:ext cx="%d" cy="%d"/>`, a.Ext.CX, a.Ext.CY)
	}
	fmt.Fprintf(out, `<xdr:graphicFrame><xdr:nvGraphicFramePr><xdr:cNvPr id="%d" name="%s" descr="%s"/><xdr:cNvGraphicFramePr/></xdr:nvGraphicFramePr><xdr:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/></xdr:xfrm><a:graphic><a:graphicData uri="%s"><c:chart r:id="rId%d"/></a:graphicData></a:graphic></xdr:graphicFrame><xdr:clientData/></xdr:%s>`,
		number+1, escapeXML(chartDrawingName(chart)), escapeXML(chart.Description), nsChart, number, element)
}

// xlsxVal is a DrawingML scalar encoded as an element's val attribute.
type xlsxVal struct {
	Value string `xml:"val,attr"`
}

type xlsxTitle struct {
	Runs    []string `xml:"tx>rich>p>r>t"`
	Formula string   `xml:"tx>strRef>f"`
	Cache   string   `xml:"tx>strRef>strCache>pt>v"`
}

func (t xlsxTitle) text() string {
	if t.Formula != "" {
		return t.Cache
	}
	return strings.Join(t.Runs, "")
}

type xlsxGroup struct {
	CrossAxis    xlsxVal     `xml:"crossAx"`
	Crosses      xlsxVal     `xml:"crosses"`
	CrossesAt    *xlsxVal    `xml:"crossesAt"`
	Scaling      xlsxScaling `xml:"scaling"`
	Marker       xlsxVal     `xml:"marker"`
	BaseTimeUnit xlsxVal     `xml:"baseTimeUnit"`

	ScatterStyle   xlsxVal `xml:"scatterStyle"`
	SizeRepresents xlsxVal `xml:"sizeRepresents"`
	Bubble3D       xlsxVal `xml:"bubble3D"`
	BubbleScale    xlsxVal `xml:"bubbleScale"`
	XMLName        xml.Name
	Direction      xlsxVal      `xml:"barDir"`
	Grouping       xlsxVal      `xml:"grouping"`
	Series         []xlsxSeries `xml:"ser"`
	AxisIDs        []xlsxVal    `xml:"axId"`
}

type xlsxSeries struct {
	Order             xlsxVal     `xml:"order"`
	Points            []xlsxPoint `xml:"dPt"`
	X                 string      `xml:"xVal>numRef>f"`
	Y                 string      `xml:"yVal>numRef>f"`
	Size              string      `xml:"bubbleSize>numRef>f"`
	Symbol            xlsxVal     `xml:"marker>symbol"`
	MarkerColor       xlsxVal     `xml:"marker>spPr>solidFill>srgbClr"`
	Smooth            xlsxVal     `xml:"smooth"`
	NoLine            *struct{}   `xml:"spPr>ln>noFill"`
	Header            string      `xml:"tx>strRef>f"`
	Name              string      `xml:"tx>v"`
	Categories        string      `xml:"cat>strRef>f"`
	NumericCategories string      `xml:"cat>numRef>f"`
	Values            string      `xml:"val>numRef>f"`
	Fill              xlsxVal     `xml:"spPr>solidFill>srgbClr"`
	Stroke            xlsxVal     `xml:"spPr>ln>solidFill>srgbClr"`
	Trend             xlsxVal     `xml:"trendline>trendlineType"`
	ErrorType         xlsxVal     `xml:"errBars>errValType"`
	ErrorCenter       xlsxVal     `xml:"errBars>errBarType"`
	Error             xlsxVal     `xml:"errBars>val"`
}

// Numeric IDs are inert. Never replay an imported XML style fragment.
func nativeChartStyle(value any) int {
	text, ok := value.(string)
	if !ok || len(text) > 2 {
		return 0
	}
	id, err := strconv.Atoi(text)
	if err != nil || id < 1 || id > 48 || strconv.Itoa(id) != text {
		return 0
	}
	return id
}

type xlsxChart struct {
	Style   *xlsxVal  `xml:"style"`
	XMLName xml.Name  `xml:"http://schemas.openxmlformats.org/drawingml/2006/chart chartSpace"`
	Title   xlsxTitle `xml:"chart>title"`
	Plot    struct {
		Axes   []xlsxValueAxis `xml:"valAx"`
		Groups []xlsxGroup     `xml:",any"`
	} `xml:"chart>plotArea"`
}
