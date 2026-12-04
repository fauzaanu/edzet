package mcp

import (
	"context"

	"fusedocs/internal/ai"
	"fusedocs/internal/model"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type attachmentInput struct {
	Path   string `json:"path" jsonschema:"Exact attachment path from the current turn"`
	Offset int    `json:"offset,omitempty" jsonschema:"Use nextOffset to continue reading a document"`
}

type attachmentText struct {
	Markdown   string `json:"markdown"`
	NextOffset int    `json:"nextOffset,omitempty"`
}

func registerAttachments(cat *toolCatalog, files []ai.AttachedFile) {
	if len(files) == 0 {
		return
	}
	allowed := make(map[string]ai.AttachedFile, len(files))
	for _, file := range files {
		allowed[file.Path] = file
	}
	toolRaw(cat, "attachments", "read_attachment",
		"Read an explicitly attached image or extract Markdown from an attached document. Use nextOffset to continue reading.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in attachmentInput) (*sdk.CallToolResult, attachmentText, error) {
			file, ok := allowed[in.Path]
			if !ok {
				return nil, attachmentText{}, &model.Error{Code: model.ErrValidation, Message: "path is not attached to this AI run"}
			}
			if file.Kind == "image" {
				data, mime, err := file.Image()
				if err != nil {
					return nil, attachmentText{}, err
				}
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.ImageContent{Data: data, MIMEType: mime}}}, attachmentText{}, nil
			}
			markdown, next, err := file.Markdown(ctx, in.Offset)
			if err != nil {
				return nil, attachmentText{}, err
			}
			return nil, attachmentText{Markdown: markdown, NextOffset: next}, nil
		})
}
