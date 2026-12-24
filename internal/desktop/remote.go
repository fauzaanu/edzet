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

func (s *RemoteService) StartWithOptions(ctx context.Context, opts remote.StartOptions) (remote.Status, error) {
	if err := s.check(ctx); err != nil {
		return remote.Status{}, err
	}
	return s.manager.StartWithOptions(ctx, opts), nil
}

func (s *RemoteService) CloudflaredStatus(ctx context.Context) (remote.CloudflaredStatus, error) {
	if err := s.check(ctx); err != nil {
		return remote.CloudflaredStatus{}, err
	}
	return s.manager.CloudflaredStatus(ctx), nil
}

func (s *RemoteService) Stop(ctx context.Context) (remote.Status, error) {
	if err := s.check(ctx); err != nil {
		return remote.Status{}, err
	}
	return s.manager.Stop(), nil
}
func (s *RemoteService) RestartTunnel(ctx context.Context) (remote.Status, error) {
	if err := s.check(ctx); err != nil {
		return remote.Status{}, err
	}
	return s.manager.RestartTunnel(ctx), nil
}
func (s *RemoteService) Status(ctx context.Context) (remote.Status, error) {
	if err := s.check(ctx); err != nil {
		return remote.Status{}, err
	}
	return s.manager.Status(), nil
}
