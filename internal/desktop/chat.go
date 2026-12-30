package desktop

import (
	"context"

	"edzet/internal/app"
	"edzet/internal/chat"
)

// ChatService exposes stored chat threads and their sub-agent tasks to
// Edzet's own frontend. Changes arrive as chat:changed and chat:subagent
// events.
type ChatService struct {
	core
	chats          *app.Chats
	subagents      *app.Subagents
	schedulesReady func()
}

func NewChatService(gate *CoreGate, chats *app.Chats, subagents *app.Subagents, schedulesReady func()) *ChatService {
	return &ChatService{core: core{gate}, chats: chats, subagents: subagents, schedulesReady: schedulesReady}
}

func (s *ChatService) ListThreads(ctx context.Context, request chat.ListThreadsRequest) (chat.ThreadPage, error) {
	if err := s.check(ctx); err != nil {
		return chat.ThreadPage{}, err
	}
	return s.chats.ListThreads(ctx, request)
}

func (s *ChatService) GetThread(ctx context.Context, threadID string) (chat.Thread, error) {
	if err := s.check(ctx); err != nil {
		return chat.Thread{}, err
	}
	return s.chats.GetThread(ctx, threadID)
}

// ListMessages pages a thread newest first. Pass the page's nextCursor to
// read older messages.
func (s *ChatService) ListMessages(ctx context.Context, threadID, cursor string, limit int) (chat.MessagePage, error) {
	if err := s.check(ctx); err != nil {
		return chat.MessagePage{}, err
	}
	return s.chats.ListMessages(ctx, threadID, cursor, limit)
}

func (s *ChatService) CreateThread(ctx context.Context, request chat.CreateThreadRequest) (chat.Thread, error) {
	if err := s.check(ctx); err != nil {
		return chat.Thread{}, err
	}
	return s.chats.CreateThread(ctx, request)
}

func (s *ChatService) RenameThread(ctx context.Context, threadID, title string) (chat.Thread, error) {
	if err := s.check(ctx); err != nil {
		return chat.Thread{}, err
	}
	return s.chats.RenameThread(ctx, threadID, title)
}

func (s *ChatService) ArchiveThread(ctx context.Context, threadID string, archived bool) (chat.Thread, error) {
	if err := s.check(ctx); err != nil {
		return chat.Thread{}, err
	}
	return s.chats.ArchiveThread(ctx, threadID, archived)
}

// DeleteThread removes a chat, its messages and its sub-agent threads, and
// reports how many went with it.
func (s *ChatService) DeleteThread(ctx context.Context, threadID string) (chat.DeleteResult, error) {
	if err := s.check(ctx); err != nil {
		return chat.DeleteResult{}, err
	}
	return s.chats.DeleteThread(ctx, threadID)
}

func (s *ChatService) UpdateSettings(ctx context.Context, threadID string, settings chat.ThreadSettings) (chat.Thread, error) {
	if err := s.check(ctx); err != nil {
		return chat.Thread{}, err
	}
	return s.chats.UpdateSettings(ctx, threadID, settings)
}

// ReplaceHistory replaces a thread's stored conversation messages with
// human-authored or edited turns and clears all cached provider sessions.
func (s *ChatService) ReplaceHistory(ctx context.Context, threadID string, messages []chat.EditableMessage) ([]chat.Message, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.chats.ReplaceHistory(ctx, threadID, messages)
}

// ImportLegacyChats stores chats saved in localStorage by earlier versions,
// once per storage key and up to 50 per call.
func (s *ChatService) ImportLegacyChats(ctx context.Context, items []chat.LegacyConversation) (chat.ImportResult, error) {
	if err := s.check(ctx); err != nil {
		return chat.ImportResult{}, err
	}
	return s.chats.ImportLegacyChats(ctx, items)
}

func (s *ChatService) ListSubagents(ctx context.Context, parentThreadID string) ([]chat.Subagent, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.subagents.List(ctx, parentThreadID)
}

func (s *ChatService) GetSubagent(ctx context.Context, taskID string) (chat.Subagent, error) {
	if err := s.check(ctx); err != nil {
		return chat.Subagent{}, err
	}
	return s.subagents.Get(ctx, taskID)
}

func (s *ChatService) CancelSubagent(ctx context.Context, taskID string) (chat.Subagent, error) {
	if err := s.check(ctx); err != nil {
		return chat.Subagent{}, err
	}
	return s.subagents.CancelByUser(ctx, taskID)
}

func (s *ChatService) CancelSchedule(ctx context.Context, threadID, id string) (bool, error) {
	if err := s.check(ctx); err != nil {
		return false, err
	}
	return s.chats.CancelSchedule(ctx, threadID, id)
}

// SchedulesReady signals that chat listeners and plugin providers are loaded.
func (s *ChatService) SchedulesReady(ctx context.Context) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	s.schedulesReady()
	return nil
}
