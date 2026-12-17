package desktop

import (
	"context"

	"edzet/internal/remote"
)

// RemoteService is only accessible to Edzet's own desktop UI.
type RemoteService struct {
	core
	manager *remote.Manager
}

func NewRemoteService(gate *CoreGate, manager *remote.Manager) *RemoteService {
	return &RemoteService{core{gate}, manager}
}

func (s *RemoteService) Start(ctx context.Context, relay string) (remote.Status, error) {
	if err := s.check(ctx); err != nil {
		return remote.Status{}, err
	}
	return s.manager.Start(ctx, relay), nil
}
func (s *RemoteService) Stop(ctx context.Context) (remote.Status, error) {
	if err := s.check(ctx); err != nil {
		return remote.Status{}, err
	}
	return s.manager.Stop(), nil
}
func (s *RemoteService) Status(ctx context.Context) (remote.Status, error) {
	if err := s.check(ctx); err != nil {
		return remote.Status{}, err
	}
	return s.manager.Status(), nil
}
