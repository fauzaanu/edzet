package export

import (
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

var kindHighlight = ast.NewNodeKind("Highlight")

type markdownHighlight struct{ ast.BaseInline }

func (*markdownHighlight) Kind() ast.NodeKind { return kindHighlight }

func (n *markdownHighlight) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

type highlightDelimiter struct{}

func (highlightDelimiter) IsDelimiter(b byte) bool { return b == '=' }

func (highlightDelimiter) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}

func (highlightDelimiter) OnMatch(int) ast.Node { return &markdownHighlight{} }

type highlightParser struct{}

func (highlightParser) Trigger() []byte { return []byte{'='} }

func (highlightParser) Parse(_ ast.Node, block text.Reader, context parser.Context) ast.Node {
	before := block.PrecendingCharacter()
	line, segment := block.PeekLine()
	delimiter := parser.ScanDelimiter(line, before, 2, highlightDelimiter{})
	if delimiter == nil || delimiter.Length != 2 || before == '=' {
		return nil
	}
	delimiter.Segment = segment.WithStop(segment.Start + delimiter.Length)
	block.Advance(delimiter.Length)
	context.PushDelimiter(delimiter)
	return delimiter
}
