package app

import (
	"context"
	"errors"
	"fmt"

	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/vault"
)

// deckKey is the frontmatter key holding a presentation's deck settings
// (theme, slide size, masters and transition defaults).
const deckKey = "deck"

// presentationBody rebuilds the stored body of a presentation file: the deck
// settings from its frontmatter joined with its Marp-style slides. A file
// without deck settings gets the defaults.
func presentationBody(file vault.File) (string, error) {
	settings := presentations.DefaultSettings(presentations.Size16x9)
	if _, err := file.Decode(deckKey, &settings); err != nil {
		return "", err
	}
	return presentations.JoinBody(settings, file.Body), nil
}

// setPresentation moves the deck settings of a stored body into the file's
// frontmatter so the vault file is plain Marp-style Markdown with YAML
// settings. Unknown frontmatter keys stay as they were.
func setPresentation(file *vault.File, body string) error {
	settings, slides, err := presentations.SplitBody(body)
	if err != nil {
		return invalid("%s", err.Error())
	}
	file.Body = slides
	return file.Set(deckKey, settings)
}

// GetPresentation reads a presentation document and its parsed deck.
func (w *Workspace) GetPresentation(ctx context.Context, id string) (model.Document, presentations.Deck, error) {
	document, err := w.GetDocument(ctx, id)
	if err != nil {
		return model.Document{}, presentations.Deck{}, err
	}
	if document.Kind != model.DocumentPresentation {
		return model.Document{}, presentations.Deck{}, invalid("document %s is not a presentation", id)
	}
	deck, err := presentations.Parse(document.Body)
	if err != nil {
		return model.Document{}, presentations.Deck{}, invalid("%s", err.Error())
	}
	return document, deck, nil
}

// CreatePresentation creates a presentation document holding the deck.
func (w *Workspace) CreatePresentation(ctx context.Context, projectID string, folderID *string, title string, deck presentations.Deck) (model.Document, error) {
	deck.Normalize()
	return w.CreateDocument(ctx, model.Document{ProjectID: projectID, FolderID: folderID, Kind: model.DocumentPresentation,
		Title: title, Body: presentations.Serialize(deck)})
}

// EditPresentation applies edit to the deck of a presentation saved at the
// expected version. A stale version fails with a conflict, so an AI or MCP
// edit never overwrites changes it has not read.
func (w *Workspace) EditPresentation(ctx context.Context, id string, version int, edit func(*presentations.Deck) error) (model.Document, presentations.Deck, error) {
	document, deck, err := w.GetPresentation(ctx, id)
	if err != nil {
		return model.Document{}, presentations.Deck{}, err
	}
	if version != document.Version {
		return model.Document{}, presentations.Deck{}, &model.Error{Code: model.ErrConflict,
			Message: fmt.Sprintf("presentation changed: expected version %d, found %d; read it again before editing", version, document.Version)}
	}
	if err := edit(&deck); err != nil {
		var domain *model.Error
		if errors.As(err, &domain) {
			return model.Document{}, presentations.Deck{}, err
		}
		return model.Document{}, presentations.Deck{}, invalid("%s", err.Error())
	}
	deck.Normalize()
	document.Body = presentations.Serialize(deck)
	document, err = w.UpdateDocument(ctx, document, version)
	return document, deck, err
}
