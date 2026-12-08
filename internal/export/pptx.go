package export

import (
	"io"

	"edzet/internal/model"
	"edzet/internal/presentations"
)

// maxPPTXImage bounds one image embedded in a PPTX export.
const maxPPTXImage = 16 << 20

// PPTX renders a presentation as native PowerPoint. Images come from the
// vault assets/ folder through its confined media reader.
func PPTX(d Document) ([]byte, error) {
	if d.Kind != model.DocumentPresentation {
		return nil, &model.Error{Code: model.ErrValidation, Message: "PPTX export is available for presentations only"}
	}
	deck, err := presentations.Parse(d.Source)
	if err != nil {
		return nil, &model.Error{Code: model.ErrValidation, Message: err.Error()}
	}
	var media presentations.MediaReader
	if d.Media != nil {
		media = func(src string) ([]byte, error) {
			file, _, err := d.Media.OpenMedia(src)
			if err != nil {
				return nil, err
			}
			defer file.Close()
			data, err := io.ReadAll(io.LimitReader(file, maxPPTXImage+1))
			if err == nil && len(data) > maxPPTXImage {
				return nil, &model.Error{Code: model.ErrValidation, Message: "image is too large for PPTX export"}
			}
			return data, err
		}
	}
	return presentations.PPTX(d.Title, deck, media)
}
