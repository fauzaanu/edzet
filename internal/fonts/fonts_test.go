package fonts

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unicode/utf16"

	"golang.org/x/image/font/sfnt"
)

func TestScanDirs(t *testing.T) {
	dir := t.TempDir()

	// 1. Latin-only font ("Alpha Sans").
	alpha := buildMinimalTTF("Alpha Sans", "", []rune{'A', 'a'})
	if _, err := sfnt.Parse(alpha); err != nil {
		t.Fatalf("sfnt.Parse(alpha): %v", err)
	}
	writeTestFile(t, filepath.Join(dir, "alpha.ttf"), alpha)

	// 2. Thaana-only font ("MV Test") + a second face of "MV Test" with Latin to test OR-merging.
	writeTestFile(t, filepath.Join(dir, "mv-regular.ttf"), buildMinimalTTF("MV Test", "", []rune{'ހ', 'ށ'}))
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(sub, "mv-latin.otf"), buildMinimalTTF("MV Test", "", []rune{'A', 'a'}))

	// 3. Hidden system family starting with "." should be skipped.
	writeTestFile(t, filepath.Join(dir, "hidden.ttf"), buildMinimalTTF(".SF NS", "", []rune{'A', 'a'}))

	// 4. Typographic family fallback when NameIDFamily is empty.
	writeTestFile(t, filepath.Join(dir, "typo.otf"), buildMinimalTTF("", "Zebra Serif", []rune{'A', 'a'}))

	// 5. TTC collection with two faces.
	ttc := buildMinimalTTC([][]byte{
		buildMinimalTTF("Beta Mono", "", []rune{'A', 'a'}),
		buildMinimalTTF("Gamma Thaana", "", []rune{'ހ'}),
	})
	writeTestFile(t, filepath.Join(dir, "bundle.ttc"), ttc)

	// 6. Corrupt font file should be ignored gracefully.
	writeTestFile(t, filepath.Join(dir, "corrupt.ttf"), []byte("not a font"))

	// 7. Symlink should be skipped.
	symTarget := filepath.Join(t.TempDir(), "linked.ttf")
	writeTestFile(t, symTarget, buildMinimalTTF("Linked Font", "", []rune{'A', 'a'}))
	_ = os.Symlink(symTarget, filepath.Join(dir, "linked.ttf"))

	// 8. Depth > 4 should be skipped (dir/1/2/3/4/5/deep.ttf has depth 6).
	deepDir := filepath.Join(dir, "d1", "d2", "d3", "d4", "d5")
	if err := os.MkdirAll(deepDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(deepDir, "deep.ttf"), buildMinimalTTF("Deep Font", "", []rune{'A', 'a'}))

	got, err := ScanDirs(t.Context(), []string{dir, filepath.Join(dir, "nonexistent")})
	if err != nil {
		t.Fatalf("ScanDirs error: %v", err)
	}

	type wantFont struct {
		family string
		thaana bool
		latin  bool
	}
	want := []wantFont{
		{family: "Alpha Sans", thaana: false, latin: true},
		{family: "Beta Mono", thaana: false, latin: true},
		{family: "Gamma Thaana", thaana: true, latin: false},
		{family: "MV Test", thaana: true, latin: true},
		{family: "Zebra Serif", thaana: false, latin: true},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d fonts %+v, want %d %+v", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i].Family != want[i].family || got[i].Thaana != want[i].thaana || got[i].Latin != want[i].latin {
			t.Errorf("font[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestListCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := List(ctx, true); err == nil {
		t.Fatal("expected error for canceled context")
	}
}

func TestDirStampsDetectNewFontFile(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "alpha.ttf"), buildMinimalTTF("Alpha Sans", "", []rune{'A', 'a'}))

	fonts1, stamps, err := scanDirsWithStamps(t.Context(), []string{dir})
	if err != nil {
		t.Fatalf("scanDirsWithStamps: %v", err)
	}
	if len(fonts1) != 1 || fonts1[0].Family != "Alpha Sans" {
		t.Fatalf("unexpected initial fonts: %+v", fonts1)
	}
	if !dirStampsUnchanged(stamps) {
		t.Fatal("expected stamps unchanged before modification")
	}

	// Simulate installing a new font file with a newer directory mtime.
	writeTestFile(t, filepath.Join(dir, "beta.ttf"), buildMinimalTTF("Beta Sans", "", []rune{'A', 'a'}))
	future := stamps[0].modTime.Add(2 * 1e9)
	if err := os.Chtimes(dir, future, future); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if dirStampsUnchanged(stamps) {
		t.Fatal("expected stamps invalidated after adding a font file")
	}

	fonts2, _, err := scanDirsWithStamps(t.Context(), []string{dir})
	if err != nil {
		t.Fatalf("rescanDirsWithStamps: %v", err)
	}
	if len(fonts2) != 2 || fonts2[0].Family != "Alpha Sans" || fonts2[1].Family != "Beta Sans" {
		t.Fatalf("unexpected rescanned fonts: %+v", fonts2)
	}
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

type sfntTable struct {
	tag  string
	data []byte
}

func buildMinimalTTF(family, typographicFamily string, runes []rune) []byte {
	tables := []sfntTable{
		{tag: "cmap", data: buildCmapFormat4(runes)},
		{tag: "glyf", data: make([]byte, 4)},
		{tag: "head", data: buildHead()},
		{tag: "hhea", data: buildHhea()},
		{tag: "hmtx", data: make([]byte, 6)},
		{tag: "loca", data: make([]byte, 6)},
		{tag: "maxp", data: buildMaxp(2)},
		{tag: "name", data: buildNameTable(family, typographicFamily)},
		{tag: "post", data: buildPost()},
	}
	return assembleSFNT(0x00010000, tables, 0)
}

func assembleSFNT(sfntVersion uint32, tables []sfntTable, baseOffset int) []byte {
	slices.SortFunc(tables, func(a, b sfntTable) int {
		if a.tag < b.tag {
			return -1
		}
		if a.tag > b.tag {
			return 1
		}
		return 0
	})
	headerSize := 12 + len(tables)*16
	dataOffset := baseOffset + headerSize
	var body []byte
	dir := make([]byte, headerSize)
	binary.BigEndian.PutUint32(dir[0:4], sfntVersion)
	binary.BigEndian.PutUint16(dir[4:6], uint16(len(tables)))

	for i, tbl := range tables {
		padded := pad4(tbl.data)
		recOff := 12 + i*16
		copy(dir[recOff:recOff+4], tbl.tag)
		binary.BigEndian.PutUint32(dir[recOff+8:recOff+12], uint32(dataOffset+len(body)))
		binary.BigEndian.PutUint32(dir[recOff+12:recOff+16], uint32(len(tbl.data)))
		body = append(body, padded...)
	}
	out := make([]byte, 0, len(dir)+len(body))
	out = append(out, dir...)
	out = append(out, body...)
	return out
}

func buildMinimalTTC(fonts [][]byte) []byte {
	// TTC header: "ttcf", version 1.0, numFonts, offsets...
	headerSize := 12 + 4*len(fonts)
	header := make([]byte, headerSize)
	copy(header[0:4], "ttcf")
	binary.BigEndian.PutUint32(header[4:8], 0x00010000)
	binary.BigEndian.PutUint32(header[8:12], uint32(len(fonts)))

	var out []byte
	out = append(out, header...)
	for i, f := range fonts {
		fontOffset := len(out)
		binary.BigEndian.PutUint32(out[12+i*4:16+i*4], uint32(fontOffset))
		// Adjust table offsets in the sfnt directory by fontOffset.
		adjusted := slices.Clone(f)
		numTables := int(binary.BigEndian.Uint16(adjusted[4:6]))
		for t := range numTables {
			offPos := 12 + t*16 + 8
			oldOff := binary.BigEndian.Uint32(adjusted[offPos : offPos+4])
			binary.BigEndian.PutUint32(adjusted[offPos:offPos+4], oldOff+uint32(fontOffset))
		}
		out = append(out, adjusted...)
	}
	return out
}

func buildHead() []byte {
	b := make([]byte, 54)
	binary.BigEndian.PutUint32(b[0:4], 0x00010000)   // version 1.0
	binary.BigEndian.PutUint32(b[12:16], 0x5F0F3CF5) // magicNumber
	binary.BigEndian.PutUint16(b[18:20], 1000)       // unitsPerEm
	return b
}

func buildHhea() []byte {
	b := make([]byte, 36)
	binary.BigEndian.PutUint32(b[0:4], 0x00010000)
	binary.BigEndian.PutUint16(b[34:36], 1) // numberOfHMetrics
	return b
}

func buildMaxp(numGlyphs uint16) []byte {
	b := make([]byte, 32)
	binary.BigEndian.PutUint32(b[0:4], 0x00010000) // version 1.0 for TrueType
	binary.BigEndian.PutUint16(b[4:6], numGlyphs)
	return b
}

func buildPost() []byte {
	b := make([]byte, 32)
	binary.BigEndian.PutUint32(b[0:4], 0x00030000) // version 3.0
	return b
}

func buildNameTable(family, typographic string) []byte {
	type rec struct {
		id  uint16
		raw []byte
	}
	var recs []rec
	if family != "" {
		recs = append(recs, rec{id: uint16(sfnt.NameIDFamily), raw: encodeUTF16BE(family)})
	}
	if typographic != "" {
		recs = append(recs, rec{id: uint16(sfnt.NameIDTypographicFamily), raw: encodeUTF16BE(typographic)})
	}
	headerLen := 6 + len(recs)*12
	var strData []byte
	out := make([]byte, headerLen)
	binary.BigEndian.PutUint16(out[0:2], 0) // format 0
	binary.BigEndian.PutUint16(out[2:4], uint16(len(recs)))
	binary.BigEndian.PutUint16(out[4:6], uint16(headerLen))

	for i, r := range recs {
		off := 6 + i*12
		binary.BigEndian.PutUint16(out[off:off+2], 3)        // platformID: Windows
		binary.BigEndian.PutUint16(out[off+2:off+4], 1)      // encodingID: Unicode BMP
		binary.BigEndian.PutUint16(out[off+4:off+6], 0x0409) // languageID: en-US
		binary.BigEndian.PutUint16(out[off+6:off+8], r.id)
		binary.BigEndian.PutUint16(out[off+8:off+10], uint16(len(r.raw)))
		binary.BigEndian.PutUint16(out[off+10:off+12], uint16(len(strData)))
		strData = append(strData, r.raw...)
	}
	return append(out, strData...)
}

func buildCmapFormat4(runes []rune) []byte {
	sorted := slices.Clone(runes)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)

	// One segment per rune plus the 0xFFFF sentinel segment.
	segCount := len(sorted) + 1
	segCountX2 := uint16(segCount * 2)
	subtableLen := 16 + segCount*8

	sub := make([]byte, subtableLen)
	binary.BigEndian.PutUint16(sub[0:2], 4) // format 4
	binary.BigEndian.PutUint16(sub[2:4], uint16(subtableLen))
	binary.BigEndian.PutUint16(sub[6:8], segCountX2)

	endCodeOff := 14
	startCodeOff := endCodeOff + segCount*2 + 2 // +2 for reservedPad
	idDeltaOff := startCodeOff + segCount*2
	idRangeOff := idDeltaOff + segCount*2

	for i, r := range sorted {
		cp := uint16(r)
		binary.BigEndian.PutUint16(sub[endCodeOff+i*2:], cp)
		binary.BigEndian.PutUint16(sub[startCodeOff+i*2:], cp)
		// Map cp -> glyph 1 via idDelta = 1 - cp (mod 65536).
		delta := uint16(1 - int(cp))
		binary.BigEndian.PutUint16(sub[idDeltaOff+i*2:], delta)
		binary.BigEndian.PutUint16(sub[idRangeOff+i*2:], 0)
	}
	last := segCount - 1
	binary.BigEndian.PutUint16(sub[endCodeOff+last*2:], 0xFFFF)
	binary.BigEndian.PutUint16(sub[startCodeOff+last*2:], 0xFFFF)
	binary.BigEndian.PutUint16(sub[idDeltaOff+last*2:], 1)
	binary.BigEndian.PutUint16(sub[idRangeOff+last*2:], 0)

	// cmap header: version 0, numTables 1, platform 3, encoding 1, offset 12.
	hdr := make([]byte, 12)
	binary.BigEndian.PutUint16(hdr[2:4], 1)
	binary.BigEndian.PutUint16(hdr[4:6], 3)
	binary.BigEndian.PutUint16(hdr[6:8], 1)
	binary.BigEndian.PutUint32(hdr[8:12], 12)
	return append(hdr, sub...)
}

func encodeUTF16BE(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, len(u)*2)
	for i, v := range u {
		binary.BigEndian.PutUint16(b[i*2:i*2+2], v)
	}
	return b
}

func pad4(b []byte) []byte {
	rem := len(b) % 4
	if rem == 0 {
		return b
	}
	out := make([]byte, len(b)+(4-rem))
	copy(out, b)
	return out
}
