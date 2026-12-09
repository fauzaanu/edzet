package benchmark

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg" // registers the JPEG decoder
	_ "image/png"  // registers the PNG decoder
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

// ocrImages holds Edzet's own OCR test pages (AGPL-3.0, like the rest of
// Edzet): original passages rendered as images.
//
//go:embed ocrdata/*.png
var ocrImages embed.FS

const (
	ocrDir               = "datasets/ocr"
	ocrIndex             = ocrDir + "/custom.json"
	maxOCRImageBytes     = 8 << 20
	maxOCRImagePixels    = 50_000_000
	maxOCRReferenceRunes = 20_000
	maxOCRTitleRunes     = 120
	maxCustomOCR         = 100
	maxOCRIndexBytes     = 16 << 20

	builtinRef       = "builtin:"
	customRef        = "custom:"
	customDifficulty = "Custom"
)

// quickOCRItems are the built-in items of a quick run, one per difficulty.
var quickOCRItems = []string{"ocr-faruma-clean", "ocr-rasmee-calligraphic", "ocr-rasmee-scan"}

// ocrItems are the built-in OCR items, easiest first.
func ocrItems() []Item {
	item := func(id, title, difficulty, reference string) Item {
		return Item{ID: id, Task: TaskOCR, Source: "edzet", Title: title, Difficulty: difficulty,
			Reference: reference, ImageRef: builtinRef + id + ".png"}
	}
	return []Item{
		item("ocr-faruma-clean", "Island library opening", "Easy",
			"އަހަރެމެންގެ ރަށުގައި އާ ކުތުބުޚާނާއެއް މިއަދު ހުޅުވިއްޖެއެވެ. މި ތަނުގައި ކުޑަކުދިންނާއި ބޮޑެތި މީހުންނަށް ކިޔޭނެ ގިނަ ފޮތް ހިމެނެއެވެ. ކޮންމެ ދުވަހަކު ހެނދުނުން ފެށިގެން ރޭގަނޑުގެ ނުވައެއް ޖަހަންދެން ކުތުބުޚާނާ ހުޅުވިފައި ހުންނާނެއެވެ."),
		item("ocr-noto-numbers", "Ferry timetable notice", "Medium",
			"ފެރީ ދަތުރުތަކުގެ ގަޑި\n\n2026 ވަނަ އަހަރުގެ ޖަނަވަރީ މަހުގެ 18 ވަނަ ދުވަހުން ފެށިގެން ފެރީ ދަތުރުތައް އާ ގަޑިއަކަށް ބަދަލުވާނެއެވެ.\n\nހެނދުނުގެ ފުރަތަމަ ފެރީ ފުރާނީ 07:30 ގައެވެ. ކޮންމެ ދަތުރެއްގައި 45 ޕެސެންޖަރުންގެ ޖާގަ އެބަހުއްޓެވެ. ޓިކެޓު ލިބެން ހުންނާނީ ބަނދަރުމަތީ ކައުންޓަރުންނެވެ."),
		item("ocr-rasmee-calligraphic", "Harbour at dusk", "Medium",
			"އިރު އޮއްސެމުން ދިޔައިރު، ފަޅުތެރެ ވަނީ ރަން ކުލައަކުން ކުލަޖެހިފައެވެ. ދޯނިތައް އެއްގަމަށް އައިސް، ހިމޭންކަމާއެކު ނަނގޫރަމުގައި އެލިފައި ތިއްބެވެ.\n\nކާފަ މަޑުމަޑުން ބުންޏެވެ. \"ކަނޑު މަޑުވާ ވަގުތު، ހިތް ވެސް މަޑުވެއެވެ.\""),
		item("ocr-mixed-tech", "Markdown technical note", "Medium",
			"Markdown ފައިލަކީ ސާދަ ލިޔުމުން ހެދިފައިވާ ފައިލެކެވެ. އޭގައި UTF-8 އެންކޯޑިން ބޭނުންކުރާނަމަ ތާނަ އަކުރުތައް ރަނގަޅަށް ރައްކާވާނެއެވެ.\n\nލިޔުން ނިމުމުން އެ ފައިލު PDF އަކަށް ބަދަލުކޮށް، އެހެން މީހުންނާ ހިއްސާކުރެވިދާނެއެވެ."),
		item("ocr-rasmee-scan", "Scanned weather notice", "Hard",
			"މޫސުމާ ބެހޭ ސަމާލުކަމަށް\n\nމިއަދު މެންދުރުފަހު ގަދަ ވައިއާއެކު ބާރު ވާރޭ ވެހިދާނެ ކަމަށް ލަފާކުރެވެއެވެ. އެހެންކަމުން ކުދި އުޅަނދުފަހަރުން ކަނޑުދަތުރު ކުރުމުގައި ސަމާލުވުން އެދެމެވެ.\n\nބަނދަރުގައި އޮންނަ ދޯނިފަހަރު ވަރުގަދަކޮށް އައްސާށެވެ."),
		item("ocr-dense-prose", "Weaving workshop story", "Hard",
			"ހުކުރު ދުވަހުގެ ހެނދުނު 9 ޖަހާއިރު، ރަށުގެ ޖަމާއަތްތެރިންގެ ގެއަށް ގިނަ ބަޔަކު އެއްވެފައި ތިއްބެވެ. އެ ދުވަހު އޮތީ ކުނާ ވިޔުން ދަސްކޮށްދޭ ވޯކްޝޮޕެވެ. ބައިވެރިންގެ ތެރޭގައި 12 އަހަރުގެ ކުއްޖަކާއި 70 އަހަރުގެ މުސްކުޅިއަކު ވެސް ހިމެނެއެވެ.\n\nދައްތަ އާމިނަ ފަށައިގަތީ ހިނިތުންވުމަކާއެކުއެވެ. \"އަވަސްވެގަންނަންޏާ ކުނާ ރީތި ނުވާނެ،\" އޭނާ ބުންޏެވެ. \"ކޮންމެ ފަނެއް ވެސް އޭގެ ތަނަށް މަޑުމަޑުން ލާންވީ.\" ކުދިން އެ ބަސްތައް އަޑުއެހީ ވަރަށް ސަމާލުކަމާއެކުއެވެ.\n\nދެ ގަޑިއިރު ފަހުން މޭޒުމަތީގައި ކުދި ކުނާ 15 އޮތެވެ. ބައެއް ކުނާގެ ކަންމަތިތައް ސީދާ ނުވި ނަމަވެސް، އެކަމާ އެއްވެސް މީހަކު ކަންބޮޑެއް ނުވިއެވެ. އަންނަ މަހު އަނެއްކާ ބައްދަލުކުރުމަށް އެންމެން އެއްބަސްވިއެވެ."),
	}
}

// CustomOCRItem is an image and its exact text, added by the writer.
type CustomOCRItem struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Difficulty string `json:"difficulty"`
	// ImageName is the stored file name.
	ImageName    string `json:"imageName"`
	ImageDataURL string `json:"imageDataUrl,omitempty"`
	Reference    string `json:"reference"`
	CreatedAt    string `json:"createdAt"`
}

// AddCustomOCRInput is a new OCR pair. ImageBase64 may be a data URL.
type AddCustomOCRInput struct {
	Title       string `json:"title"`
	ImageName   string `json:"imageName"`
	ImageBase64 string `json:"imageBase64"`
	Reference   string `json:"reference"`
}

// PickedImage is an image the writer chose from disk. It is empty when the
// dialog was cancelled.
type PickedImage struct {
	Name    string `json:"name"`
	Base64  string `json:"base64"`
	DataURL string `json:"dataUrl"`
}

// imageType checks that data is a whole PNG, JPEG or WebP image within the
// limits, and returns its file extension and MIME type.
func imageType(data []byte) (extension, mime string, err error) {
	bad := invalid("choose a PNG, JPEG or WebP image up to 8 MiB")
	if len(data) == 0 || len(data) > maxOCRImageBytes {
		return "", "", bad
	}
	config, format, decodeErr := image.DecodeConfig(bytes.NewReader(data))
	if decodeErr != nil || config.Width <= 0 || config.Height <= 0 {
		return "", "", bad
	}
	if int64(config.Width)*int64(config.Height) > maxOCRImagePixels {
		return "", "", invalid("the image has too many pixels")
	}
	switch format {
	case "png":
		extension = ".png"
	case "jpeg":
		extension = ".jpg"
	case "webp":
		extension = ".webp"
	default:
		return "", "", bad
	}
	return extension, http.DetectContentType(data), nil
}

func dataURL(mime string, data []byte) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// ReadImageFile loads an image the writer picked in a native dialog.
func ReadImageFile(name string) (PickedImage, error) {
	unreadable := invalid("the image could not be read")
	// Checked before opening, so a pipe cannot stall the dialog callback.
	if info, err := os.Stat(name); err != nil || !info.Mode().IsRegular() {
		return PickedImage{}, unreadable
	}
	file, err := os.Open(name)
	if err != nil {
		return PickedImage{}, unreadable
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxOCRImageBytes+1))
	if err != nil {
		return PickedImage{}, unreadable
	}
	_, mime, err := imageType(data)
	if err != nil {
		return PickedImage{}, err
	}
	return PickedImage{Name: filepath.Base(name), Base64: base64.StdEncoding.EncodeToString(data), DataURL: dataURL(mime, data)}, nil
}

// customIndex reads the saved pairs, without their images.
func (s storage) customIndex() ([]CustomOCRItem, error) {
	data, err := s.read(ocrIndex, maxOCRIndexBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return []CustomOCRItem{}, nil
	}
	if err != nil {
		return nil, unavailable("your OCR tests could not be read")
	}
	items := []CustomOCRItem{}
	if json.Unmarshal(data, &items) != nil {
		return nil, unavailable("your OCR test list is damaged")
	}
	// The file is on disk for anyone to edit, so names are checked again.
	return slices.DeleteFunc(items, func(i CustomOCRItem) bool {
		return !safeRunID.MatchString(i.ID) || !safeImageName(i.ImageName)
	}), nil
}

func safeImageName(name string) bool {
	extension := path.Ext(name)
	return safeRunID.MatchString(strings.TrimSuffix(name, extension)) &&
		(extension == ".png" || extension == ".jpg" || extension == ".webp")
}

func (s storage) saveCustomIndex(items []CustomOCRItem) error {
	data, err := json.Marshal(items)
	if err != nil || len(data) > maxOCRIndexBytes {
		return unavailable("your OCR tests could not be saved")
	}
	return s.write(ocrIndex, data)
}

// imageData returns the image behind an item's ImageRef.
func (s storage) imageData(ref string) (name string, data []byte, err error) {
	gone := notFound("the test image is no longer available")
	if name, ok := strings.CutPrefix(ref, builtinRef); ok {
		data, err = ocrImages.ReadFile(path.Join("ocrdata", name))
		if err != nil {
			return "", nil, gone
		}
		return name, data, nil
	}
	if name, ok := strings.CutPrefix(ref, customRef); ok && safeImageName(name) {
		data, err = s.read(path.Join(ocrDir, name), maxOCRImageBytes)
		if err != nil {
			return "", nil, gone
		}
		return name, data, nil
	}
	return "", nil, gone
}

func (s storage) imageURL(ref string) string {
	_, data, err := s.imageData(ref)
	if err != nil {
		return ""
	}
	return dataURL(http.DetectContentType(data), data)
}

// ListCustomOCR returns the writer's OCR pairs, oldest first.
func (m *Manager) ListCustomOCR() ([]CustomOCRItem, error) {
	m.ocrMu.Lock()
	defer m.ocrMu.Unlock()
	items, err := m.store.customIndex()
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].ImageDataURL = m.store.imageURL(customRef + items[i].ImageName)
	}
	return items, nil
}

// AddCustomOCR saves an image and its ground-truth text.
func (m *Manager) AddCustomOCR(in AddCustomOCRInput) (CustomOCRItem, error) {
	var none CustomOCRItem
	reference := strings.TrimSpace(strings.ReplaceAll(in.Reference, "\r\n", "\n"))
	if reference == "" || !utf8.ValidString(reference) {
		return none, invalid("enter the exact text shown in the image")
	}
	if utf8.RuneCountInString(reference) > maxOCRReferenceRunes {
		return none, invalid("the text is too long")
	}
	encoded := strings.TrimSpace(in.ImageBase64)
	if strings.HasPrefix(encoded, "data:") {
		header, body, found := strings.Cut(encoded, ",")
		if !found || !strings.HasPrefix(header, "data:image/") || !strings.HasSuffix(header, ";base64") {
			return none, invalid("choose a PNG, JPEG or WebP image up to 8 MiB")
		}
		encoded = body
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(maxOCRImageBytes) {
		return none, invalid("choose a PNG, JPEG or WebP image up to 8 MiB")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return none, invalid("the image data is damaged")
	}
	extension, mime, err := imageType(data)
	if err != nil {
		return none, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		base := filepath.Base(strings.TrimSpace(in.ImageName))
		title = strings.TrimSuffix(base, filepath.Ext(base))
	}
	if title == "" || title == "." {
		title = "My OCR test"
	}
	id := "ocr-custom-" + uuid.NewString()
	item := CustomOCRItem{ID: id, Title: truncate(title, maxOCRTitleRunes), Difficulty: customDifficulty,
		ImageName: id + extension, Reference: reference, CreatedAt: now()}

	m.ocrMu.Lock()
	defer m.ocrMu.Unlock()
	items, err := m.store.customIndex()
	if err != nil {
		return none, err
	}
	if len(items) >= maxCustomOCR {
		return none, invalid("delete an OCR test before adding another (limit 100)")
	}
	if err := m.store.write(path.Join(ocrDir, item.ImageName), data); err != nil {
		return none, err
	}
	if err := m.store.saveCustomIndex(append(items, item)); err != nil {
		_ = m.store.remove(path.Join(ocrDir, item.ImageName))
		return none, err
	}
	item.ImageDataURL = dataURL(mime, data)
	return item, nil
}

// DeleteCustomOCR removes a pair and its image. Saved runs keep their scores.
func (m *Manager) DeleteCustomOCR(id string) error {
	m.ocrMu.Lock()
	defer m.ocrMu.Unlock()
	items, err := m.store.customIndex()
	if err != nil {
		return err
	}
	at := slices.IndexFunc(items, func(i CustomOCRItem) bool { return i.ID == id })
	if at < 0 {
		return notFound("OCR test not found")
	}
	image := items[at].ImageName
	if err := m.store.saveCustomIndex(slices.Delete(items, at, at+1)); err != nil {
		return err
	}
	// The pair is already gone from the list; a leftover file is harmless.
	_ = m.store.remove(path.Join(ocrDir, image))
	return nil
}

// selectOCR picks a size's built-in items followed by all the writer's own.
func (m *Manager) selectOCR(size RunSize) ([]Item, error) {
	items := ocrItems()
	if size == SizeQuick {
		items = slices.DeleteFunc(items, func(i Item) bool { return !slices.Contains(quickOCRItems, i.ID) })
	}
	m.ocrMu.Lock()
	defer m.ocrMu.Unlock()
	custom, err := m.store.customIndex()
	if err != nil {
		return nil, err
	}
	for _, c := range custom {
		items = append(items, Item{ID: c.ID, Task: TaskOCR, Source: "custom", Title: c.Title, Difficulty: c.Difficulty,
			Reference: c.Reference, ImageRef: customRef + c.ImageName})
	}
	return items, nil
}
