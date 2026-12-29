package plugins

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"edzet/internal/model"
)

// Plugin secrets (API keys, OAuth tokens) live in the operating system's
// secure storage, never in plugins.json, a vault file, a log or an MCP
// result. Each plugin sees only its own.

const (
	// SecretService is the default service name of every Edzet plugin secret.
	SecretService = "com.edzet.app.plugins"
	// SecretServiceEnv optionally overrides the keychain service name
	// (e.g. "com.edzet.electron.plugins" for side-by-side Electron builds).
	SecretServiceEnv = "EDZET_KEYCHAIN_SERVICE"
	// SecretSetMarker is what settings show in place of a stored secret.
	SecretSetMarker = "__secretSet"
	// Redacted replaces a secret value wherever it would be shown.
	Redacted = "[REDACTED]"

	secretKeysFile      = "plugin-secret-keys.json"
	keystoreDir         = ".keystore"
	maxSecretBytes      = 8 << 10
	maxSecretsPerPlugin = 64
	minRedactLength     = 6
)

// ErrSecretNotFound is what a backend returns for a secret it does not hold.
var ErrSecretNotFound = errors.New("secret not found")

var (
	secretKeyPattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	secretServicePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// secretServiceName resolves the active keychain/secure-storage service name
// from EDZET_KEYCHAIN_SERVICE, falling back to SecretService when unset or
// invalid.
func secretServiceName() string {
	raw := strings.TrimSpace(os.Getenv(SecretServiceEnv))
	if raw == "" || !secretServicePattern.MatchString(raw) || strings.Contains(raw, "..") {
		return SecretService
	}
	return raw
}

// SecretBackend is one platform's secure storage.
type SecretBackend interface {
	// Get returns ErrSecretNotFound for an absent secret.
	Get(service, account string) (string, error)
	Set(service, account, value string) error
	// Delete succeeds for an absent secret.
	Delete(service, account string) error
}

// platformSecretBackend is set by the file of each operating system. Where it
// is nil, secrets go to the encrypted file store.
var platformSecretBackend func(dir string) SecretBackend

// defaultSecretBackend picks the platform's storage. Under go test it is
// always in memory, so no test can reach the developer's real keychain.
func defaultSecretBackend(dir string) SecretBackend {
	if testing.Testing() {
		return NewMemorySecretBackend()
	}
	if platformSecretBackend != nil {
		if backend := platformSecretBackend(dir); backend != nil {
			return backend
		}
	}
	return newFileSecretBackend(dir)
}

// NewPlatformSecretBackend gives desktop services access to the same OS
// storage with their own service identifiers, outside the plugin registry.
func NewPlatformSecretBackend(dir string) SecretBackend { return defaultSecretBackend(dir) }

// SecretStore keeps the secrets of every plugin apart. It records the key
// names of each plugin, never the values, in plugin-secret-keys.json, so all
// of a plugin's secrets can be found and deleted.
type SecretStore struct {
	dir     string
	backend SecretBackend

	mu     sync.Mutex
	loaded bool
	keys   map[string][]string
	// values caches what was read or written in this run, for redaction.
	values map[string]map[string]string
	// primed records the plugins whose values were all read once.
	primed map[string]bool
	// redactors caches compiled *Redactor instances per plugin until mutated.
	redactors map[string]*Redactor
	// pluginLocks serializes slow OS backend I/O per plugin without holding s.mu.
	pluginLocks map[string]*sync.Mutex
	// version bumps monotonically on every secret value or membership change.
	version atomic.Uint64
}

var emptyRedactor = &Redactor{}

// NewSecretStore keeps the key registry in dir. A nil backend picks the
// platform's secure storage.
func NewSecretStore(dir string, backend SecretBackend) *SecretStore {
	if backend == nil {
		backend = defaultSecretBackend(dir)
	}
	return &SecretStore{
		dir: dir, backend: backend,
		keys:        map[string][]string{},
		values:      map[string]map[string]string{},
		primed:      map[string]bool{},
		redactors:   map[string]*Redactor{},
		pluginLocks: map[string]*sync.Mutex{},
	}
}

// Version returns a monotonic counter bumped whenever any secret is set,
// deleted, or primed from secure storage.
func (s *SecretStore) Version() uint64 {
	if s == nil {
		return 0
	}
	return s.version.Load()
}

func (s *SecretStore) pluginLock(pluginID string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pluginLocks == nil {
		s.pluginLocks = map[string]*sync.Mutex{}
	}
	pl := s.pluginLocks[pluginID]
	if pl == nil {
		pl = &sync.Mutex{}
		s.pluginLocks[pluginID] = pl
	}
	return pl
}

func secretUnavailable(message string) error {
	return &model.Error{Code: model.ErrUnavailable, Message: message}
}

func checkSecretKey(pluginID, key string) error {
	if !ValidID(pluginID) {
		return invalid("plugin id is not valid")
	}
	if !secretKeyPattern.MatchString(key) {
		return invalid("a secret key is 1 to 64 letters, digits, dots, dashes or underscores")
	}
	return nil
}

func secretAccount(pluginID, key string) string { return pluginID + ":" + key }

// load reads the key registry. The caller holds s.mu.
func (s *SecretStore) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	data, err := os.ReadFile(filepath.Join(s.dir, secretKeysFile))
	if err != nil {
		return
	}
	var keys map[string][]string
	if json.Unmarshal(data, &keys) == nil && keys != nil {
		s.keys = keys
	}
}

// save writes the key registry atomically. The caller holds s.mu.
func (s *SecretStore) save() error {
	failed := secretUnavailable("the list of plugin secrets could not be saved")
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return failed
	}
	data, err := json.MarshalIndent(s.keys, "", "  ")
	if err != nil {
		return failed
	}
	temporary, err := os.CreateTemp(s.dir, ".plugin-secret-keys-*")
	if err != nil {
		return failed
	}
	defer os.Remove(temporary.Name())
	_, err = temporary.Write(data)
	if err == nil {
		err = temporary.Chmod(0600)
	}
	if err = errors.Join(err, temporary.Close()); err == nil {
		err = os.Rename(temporary.Name(), filepath.Join(s.dir, secretKeysFile))
	}
	if err != nil {
		return failed
	}
	return nil
}

func (s *SecretStore) remember(pluginID, key, value string) {
	if s.values[pluginID] == nil {
		s.values[pluginID] = map[string]string{}
	}
	s.values[pluginID][key] = value
}

// Get returns a plugin's secret. found is false when it holds none by that key.
func (s *SecretStore) Get(pluginID, key string) (value string, found bool, err error) {
	if err := checkSecretKey(pluginID, key); err != nil {
		return "", false, err
	}
	s.mu.Lock()
	s.load()
	if !slices.Contains(s.keys[pluginID], key) {
		s.mu.Unlock()
		return "", false, nil
	}
	if cached, ok := s.values[pluginID][key]; ok {
		s.mu.Unlock()
		return cached, true, nil
	}
	s.mu.Unlock()

	pl := s.pluginLock(pluginID)
	pl.Lock()
	defer pl.Unlock()

	s.mu.Lock()
	s.load()
	if !slices.Contains(s.keys[pluginID], key) {
		s.mu.Unlock()
		return "", false, nil
	}
	if cached, ok := s.values[pluginID][key]; ok {
		s.mu.Unlock()
		return cached, true, nil
	}
	s.mu.Unlock()

	value, err = s.backend.Get(secretServiceName(), secretAccount(pluginID, key))
	if errors.Is(err, ErrSecretNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, secretUnavailable("the secret could not be read from secure storage")
	}

	s.mu.Lock()
	if slices.Contains(s.keys[pluginID], key) {
		s.remember(pluginID, key, value)
		delete(s.redactors, pluginID)
		s.version.Add(1)
	}
	s.mu.Unlock()
	return value, true, nil
}

// Set stores a plugin's secret. An empty value deletes it.
func (s *SecretStore) Set(pluginID, key, value string) error {
	if value == "" {
		return s.Delete(pluginID, key)
	}
	if err := checkSecretKey(pluginID, key); err != nil {
		return err
	}
	if len(value) > maxSecretBytes {
		return invalid("a secret can be at most 8 KiB")
	}
	pl := s.pluginLock(pluginID)
	pl.Lock()
	defer pl.Unlock()

	s.mu.Lock()
	s.load()
	known := slices.Contains(s.keys[pluginID], key)
	if !known {
		if len(s.keys[pluginID]) >= maxSecretsPerPlugin {
			s.mu.Unlock()
			return invalid("a plugin can store at most %d secrets", maxSecretsPerPlugin)
		}
		// The name is recorded first: a secret that Edzet cannot find again
		// could never be deleted with its plugin.
		s.keys[pluginID] = append(s.keys[pluginID], key)
		sort.Strings(s.keys[pluginID])
		if err := s.save(); err != nil {
			s.keys[pluginID] = slices.DeleteFunc(s.keys[pluginID], func(other string) bool { return other == key })
			s.mu.Unlock()
			return err
		}
	}
	s.mu.Unlock()

	if err := s.backend.Set(secretServiceName(), secretAccount(pluginID, key), value); err != nil {
		return secretUnavailable("the secret could not be saved to secure storage")
	}

	s.mu.Lock()
	s.remember(pluginID, key, value)
	delete(s.redactors, pluginID)
	s.version.Add(1)
	s.mu.Unlock()
	return nil
}

// Delete removes one secret of a plugin. Deleting an absent secret succeeds.
func (s *SecretStore) Delete(pluginID, key string) error {
	if err := checkSecretKey(pluginID, key); err != nil {
		return err
	}
	pl := s.pluginLock(pluginID)
	pl.Lock()
	defer pl.Unlock()

	s.mu.Lock()
	s.load()
	if !slices.Contains(s.keys[pluginID], key) {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	if err := s.backend.Delete(secretServiceName(), secretAccount(pluginID, key)); err != nil && !errors.Is(err, ErrSecretNotFound) {
		return secretUnavailable("the secret could not be removed from secure storage")
	}

	s.mu.Lock()
	delete(s.values[pluginID], key)
	delete(s.redactors, pluginID)
	s.keys[pluginID] = slices.DeleteFunc(s.keys[pluginID], func(other string) bool { return other == key })
	if len(s.keys[pluginID]) == 0 {
		delete(s.keys, pluginID)
	}
	s.version.Add(1)
	err := s.save()
	s.mu.Unlock()
	return err
}

// Has reports whether a plugin stored a secret by that key. It reads only the
// key registry, never secure storage.
func (s *SecretStore) Has(pluginID, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return slices.Contains(s.keys[pluginID], key)
}

// Keys lists the key names of one plugin's secrets.
func (s *SecretStore) Keys(pluginID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return append([]string{}, s.keys[pluginID]...)
}

// DeleteAll removes every secret of a plugin, as on uninstall.
func (s *SecretStore) DeleteAll(pluginID string) error {
	pl := s.pluginLock(pluginID)
	pl.Lock()
	defer pl.Unlock()

	s.mu.Lock()
	s.load()
	keys := slices.Clone(s.keys[pluginID])
	s.mu.Unlock()

	var first error
	var deleted []string
	for _, key := range keys {
		if err := s.backend.Delete(secretServiceName(), secretAccount(pluginID, key)); err != nil && !errors.Is(err, ErrSecretNotFound) {
			if first == nil {
				first = secretUnavailable("the secret could not be removed from secure storage")
			}
			continue
		}
		deleted = append(deleted, key)
	}

	s.mu.Lock()
	if len(deleted) > 0 {
		for _, key := range deleted {
			delete(s.values[pluginID], key)
			s.keys[pluginID] = slices.DeleteFunc(s.keys[pluginID], func(other string) bool { return other == key })
		}
		if len(s.keys[pluginID]) == 0 {
			delete(s.keys, pluginID)
		}
		if err := s.save(); err != nil && first == nil {
			first = err
		}
	}
	delete(s.values, pluginID)
	delete(s.primed, pluginID)
	delete(s.redactors, pluginID)
	s.version.Add(1)
	s.mu.Unlock()
	return first
}

// prime loads every recorded secret value of pluginID into memory without
// holding s.mu across backend calls.
func (s *SecretStore) prime(pluginID string) {
	pl := s.pluginLock(pluginID)
	pl.Lock()
	defer pl.Unlock()

	s.mu.Lock()
	s.load()
	if len(s.keys[pluginID]) == 0 || s.primed[pluginID] {
		s.mu.Unlock()
		return
	}
	var missing []string
	for _, key := range s.keys[pluginID] {
		if _, cached := s.values[pluginID][key]; !cached {
			missing = append(missing, key)
		}
	}
	s.mu.Unlock()

	fetched := make(map[string]string, len(missing))
	hadError := false
	for _, key := range missing {
		value, err := s.backend.Get(secretServiceName(), secretAccount(pluginID, key))
		if err == nil {
			fetched[key] = value
		} else if !errors.Is(err, ErrSecretNotFound) {
			hadError = true
		}
	}

	s.mu.Lock()
	for key, value := range fetched {
		if slices.Contains(s.keys[pluginID], key) {
			s.remember(pluginID, key, value)
		}
	}
	if !hadError {
		s.primed[pluginID] = true
	}
	delete(s.redactors, pluginID)
	if len(fetched) > 0 {
		s.version.Add(1)
	}
	s.mu.Unlock()
}

// Values returns the plugin's redactable secret values (len >= minRedactLength)
// and the store's current monotonic version without constructing a Redactor.
func (s *SecretStore) Values(pluginID string) ([]string, uint64) {
	s.mu.Lock()
	s.load()
	keys := s.keys[pluginID]
	if len(keys) == 0 {
		ver := s.version.Load()
		s.mu.Unlock()
		return nil, ver
	}
	primed := s.primed[pluginID]
	s.mu.Unlock()

	if !primed {
		s.prime(pluginID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	keys = s.keys[pluginID]
	var values []string
	for _, key := range keys {
		if value := s.values[pluginID][key]; len(value) >= minRedactLength {
			values = append(values, value)
		}
	}
	return values, s.version.Load()
}

// Redactor returns a cached scrubber for every secret a plugin stores. A plugin
// with no secrets costs nothing: secure storage is read only for recorded keys.
func (s *SecretStore) Redactor(pluginID string) *Redactor {
	s.mu.Lock()
	s.load()
	keys := s.keys[pluginID]
	if len(keys) == 0 {
		s.mu.Unlock()
		return emptyRedactor
	}
	if s.primed[pluginID] {
		if cached := s.redactors[pluginID]; cached != nil {
			s.mu.Unlock()
			return cached
		}
	}
	primed := s.primed[pluginID]
	s.mu.Unlock()

	if !primed {
		s.prime(pluginID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	keys = s.keys[pluginID]
	if len(keys) == 0 {
		return emptyRedactor
	}
	if cached := s.redactors[pluginID]; cached != nil {
		return cached
	}
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, s.values[pluginID][key])
	}
	r := NewRedactor(values...)
	if s.redactors == nil {
		s.redactors = map[string]*Redactor{}
	}
	s.redactors[pluginID] = r
	return r
}

// Redactor replaces known secret values with [REDACTED].
type Redactor struct {
	replacer *strings.Replacer
}

// NewRedactor scrubs the given values. Values shorter than 6 characters are
// left alone: they would match ordinary text.
func NewRedactor(values ...string) *Redactor {
	var kept []string
	for _, value := range values {
		if len(value) < minRedactLength || slices.Contains(kept, value) {
			continue
		}
		kept = append(kept, value)
		// A secret inside a JSON string may be escaped.
		if encoded, err := json.Marshal(value); err == nil {
			if inner := string(encoded[1 : len(encoded)-1]); inner != value {
				kept = append(kept, inner)
			}
		}
	}
	if len(kept) == 0 {
		return &Redactor{}
	}
	// Longer values first, so a secret that contains another is replaced whole.
	sort.SliceStable(kept, func(i, j int) bool { return len(kept[i]) > len(kept[j]) })
	pairs := make([]string, 0, len(kept)*2)
	for _, value := range kept {
		pairs = append(pairs, value, Redacted)
	}
	return &Redactor{replacer: strings.NewReplacer(pairs...)}
}

// Redact scrubs a string.
func (r *Redactor) Redact(text string) string {
	if r == nil || r.replacer == nil || text == "" {
		return text
	}
	return r.replacer.Replace(text)
}

// RedactValue scrubs every string inside a decoded JSON value.
func (r *Redactor) RedactValue(value any) any {
	if r == nil || r.replacer == nil {
		return value
	}
	switch typed := value.(type) {
	case string:
		return r.Redact(typed)
	case []any:
		for i, item := range typed {
			typed[i] = r.RedactValue(item)
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			scrubbed := r.Redact(key)
			if scrubbed != key {
				delete(typed, key)
			}
			typed[scrubbed] = r.RedactValue(item)
		}
		return typed
	}
	return value
}

// chunkedBackend splits a long secret over several entries, for storage that
// caps the size of one. The first entry starts with the number of entries.
type chunkedBackend struct {
	inner SecretBackend
}

const (
	secretChunkBytes = 1800
	secretMaxChunks  = 8
)

func chunkAccount(account string, chunk int) string {
	if chunk == 0 {
		return account
	}
	return account + "+" + strconv.Itoa(chunk)
}

// count reads how many entries a stored secret uses, and its first part.
func (b chunkedBackend) count(service, account string) (int, string, error) {
	first, err := b.inner.Get(service, account)
	if err != nil {
		return 0, "", err
	}
	head, rest, ok := strings.Cut(first, ":")
	chunks, err := strconv.Atoi(head)
	if !ok || err != nil || chunks < 1 || chunks > secretMaxChunks {
		return 0, "", errors.New("stored secret is damaged")
	}
	return chunks, rest, nil
}

func (b chunkedBackend) Get(service, account string) (string, error) {
	chunks, value, err := b.count(service, account)
	if err != nil {
		return "", err
	}
	for chunk := 1; chunk < chunks; chunk++ {
		part, err := b.inner.Get(service, chunkAccount(account, chunk))
		if err != nil {
			return "", errors.New("stored secret is damaged")
		}
		value += part
	}
	return value, nil
}

func (b chunkedBackend) Set(service, account, value string) error {
	chunks := max(1, (len(value)+secretChunkBytes-1)/secretChunkBytes)
	if chunks > secretMaxChunks {
		return errors.New("secret is too large")
	}
	previous, _, _ := b.count(service, account)
	for chunk := chunks - 1; chunk >= 0; chunk-- {
		part := value[chunk*secretChunkBytes : min(len(value), (chunk+1)*secretChunkBytes)]
		if chunk == 0 {
			part = strconv.Itoa(chunks) + ":" + part
		}
		if err := b.inner.Set(service, chunkAccount(account, chunk), part); err != nil {
			return err
		}
	}
	for chunk := chunks; chunk < previous; chunk++ {
		_ = b.inner.Delete(service, chunkAccount(account, chunk))
	}
	return nil
}

func (b chunkedBackend) Delete(service, account string) error {
	chunks, _, err := b.count(service, account)
	if errors.Is(err, ErrSecretNotFound) {
		return nil
	}
	if err != nil {
		chunks = secretMaxChunks
	}
	for chunk := chunks - 1; chunk >= 1; chunk-- {
		_ = b.inner.Delete(service, chunkAccount(account, chunk))
	}
	return b.inner.Delete(service, account)
}

// ---- Encrypted file store, for systems without a keyring ----

// fileSecretBackend keeps each secret in its own AES-256-GCM file under
// <dir>/.keystore, keyed by a random key file that only the user can read.
// It protects against other users and casual copies of one file, not against
// someone who can read the whole folder.
type fileSecretBackend struct {
	dir string
	mu  sync.Mutex
}

func newFileSecretBackend(dir string) *fileSecretBackend {
	return &fileSecretBackend{dir: filepath.Join(dir, keystoreDir)}
}

func (b *fileSecretBackend) cipher() (cipher.AEAD, error) {
	if err := os.MkdirAll(b.dir, 0700); err != nil {
		return nil, err
	}
	keyPath := filepath.Join(b.dir, "key")
	key, err := os.ReadFile(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		file, createErr := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if createErr != nil {
			return nil, createErr
		}
		_, err = file.Write(key)
		if err = errors.Join(err, file.Close()); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("keystore key is damaged")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (b *fileSecretBackend) path(service, account string) string {
	sum := sha256.Sum256([]byte(service + "\x00" + account))
	return filepath.Join(b.dir, hex.EncodeToString(sum[:16])+".secret")
}

func (b *fileSecretBackend) Get(service, account string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	data, err := os.ReadFile(b.path(service, account))
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrSecretNotFound
	}
	if err != nil {
		return "", err
	}
	sealed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return "", err
	}
	aead, err := b.cipher()
	if err != nil {
		return "", err
	}
	if len(sealed) < aead.NonceSize() {
		return "", errors.New("stored secret is damaged")
	}
	plain, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], []byte(service+"\x00"+account))
	if err != nil {
		return "", errors.New("stored secret is damaged")
	}
	return string(plain), nil
}

func (b *fileSecretBackend) Set(service, account, value string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	aead, err := b.cipher()
	if err != nil {
		return err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := aead.Seal(nonce, nonce, []byte(value), []byte(service+"\x00"+account))
	target := b.path(service, account)
	temporary := target + ".tmp"
	if err := os.WriteFile(temporary, []byte(base64.StdEncoding.EncodeToString(sealed)), 0600); err != nil {
		return err
	}
	if err := os.Rename(temporary, target); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

func (b *fileSecretBackend) Delete(service, account string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := os.Remove(b.path(service, account)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
