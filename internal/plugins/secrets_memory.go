package plugins

import "sync"

// MemorySecretBackend keeps secrets in memory. Tests use it, so none of them
// touches the real keychain of the machine they run on.
type MemorySecretBackend struct {
	mu     sync.Mutex
	values map[string]string
}

func NewMemorySecretBackend() *MemorySecretBackend {
	return &MemorySecretBackend{values: map[string]string{}}
}

func (b *MemorySecretBackend) Get(service, account string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	value, ok := b.values[service+"\x00"+account]
	if !ok {
		return "", ErrSecretNotFound
	}
	return value, nil
}

func (b *MemorySecretBackend) Set(service, account, value string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.values[service+"\x00"+account] = value
	return nil
}

func (b *MemorySecretBackend) Delete(service, account string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.values, service+"\x00"+account)
	return nil
}

// Len reports how many secrets are stored.
func (b *MemorySecretBackend) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.values)
}
