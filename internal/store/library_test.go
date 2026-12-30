package store

import (
	"encoding/json"
	"testing"

	"edzet/internal/model"
)

func TestValidatePresentationTemplate(t *testing.T) {
	t.Parallel()
	s, err := Open(t.Context(), t.TempDir()+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	content, err := json.Marshal(model.DocumentSnapshot{
		Kind: model.DocumentPresentation,
		Body: "# Slide 1\n\n---\n\n# Slide 2\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := s.Templates().Create(t.Context(), model.Template{
		Name:    "Pitch Deck",
		Kind:    model.DocumentPresentation,
		Content: content,
	})
	if err != nil {
		t.Fatalf("Create presentation template: %v", err)
	}
	if created.Kind != model.DocumentPresentation || created.Name != "Pitch Deck" {
		t.Fatalf("created = %+v", created)
	}
	got, err := s.Templates().Get(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("Get presentation template: %v", err)
	}
	if got.Kind != model.DocumentPresentation {
		t.Fatalf("got.Kind = %q, want %q", got.Kind, model.DocumentPresentation)
	}
}
