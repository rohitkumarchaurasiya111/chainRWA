package storage

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/syndtr/goleveldb/leveldb"
	"github.com/syndtr/goleveldb/leveldb/opt"
)

// ErrNotFound is returned when a requested key does not exist in the KeyValueStore.
var ErrNotFound = errors.New("key not found")

// KeyValueStore represents the abstract key-value persistence interface required by ChainRWA.
type KeyValueStore interface {
	Get(key []byte) ([]byte, error)
	Put(key []byte, value []byte) error
	Delete(key []byte) error
	Close() error
	Has(key []byte) (bool, error)
}

// LevelDBStore is a disk-backed LevelDB implementation of KeyValueStore.
type LevelDBStore struct {
	db   *leveldb.DB
	path string
}

// NewLevelDBStore initializes or opens an embedded LevelDB database at the specified directory.
func NewLevelDBStore(path string) (*LevelDBStore, error) {
	if err := os.MkdirAll(path, 0755); err != nil {
		return nil, fmt.Errorf("failed to create leveldb directory %q: %w", path, err)
	}

	opts := &opt.Options{
		CompactionTableSize: 32 * opt.MiB,
		WriteBuffer:         16 * opt.MiB,
	}

	db, err := leveldb.OpenFile(path, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to open leveldb at %q: %w", path, err)
	}

	return &LevelDBStore{
		db:   db,
		path: path,
	}, nil
}

// Get retrieves the value associated with key. Returns ErrNotFound if missing.
func (s *LevelDBStore) Get(key []byte) ([]byte, error) {
	val, err := s.db.Get(key, nil)
	if err != nil {
		if errors.Is(err, leveldb.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	// Return a copy so caller modifications don't mutate DB buffers
	res := make([]byte, len(val))
	copy(res, val)
	return res, nil
}

// Put writes or overwrites the key-value pair.
func (s *LevelDBStore) Put(key []byte, value []byte) error {
	return s.db.Put(key, value, nil)
}

// Delete removes the key from the store.
func (s *LevelDBStore) Delete(key []byte) error {
	return s.db.Delete(key, nil)
}

// Has checks if the key exists without loading full value payload.
func (s *LevelDBStore) Has(key []byte) (bool, error) {
	return s.db.Has(key, nil)
}

// Close gracefully releases LevelDB locks and flushes memtables to disk.
func (s *LevelDBStore) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

// MemoryStore is an in-memory thread-safe implementation of KeyValueStore, ideal for testing.
type MemoryStore struct {
	mu   sync.RWMutex
	data map[string][]byte
}

// NewMemoryStore initializes a new in-memory KeyValueStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		data: make(map[string][]byte),
	}
}

// Get retrieves a copy of the value for the given key.
func (m *MemoryStore) Get(key []byte) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	val, ok := m.data[string(key)]
	if !ok {
		return nil, ErrNotFound
	}
	res := make([]byte, len(val))
	copy(res, val)
	return res, nil
}

// Put stores a copy of the value under key.
func (m *MemoryStore) Put(key []byte, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	valCopy := make([]byte, len(value))
	copy(valCopy, value)
	m.data[string(key)] = valCopy
	return nil
}

// Delete removes a key from memory.
func (m *MemoryStore) Delete(key []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.data, string(key))
	return nil
}

// Has checks if key exists in memory.
func (m *MemoryStore) Has(key []byte) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	_, ok := m.data[string(key)]
	return ok, nil
}

// Close clears the in-memory map.
func (m *MemoryStore) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.data = make(map[string][]byte)
	return nil
}
