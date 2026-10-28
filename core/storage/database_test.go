package storage_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"chainRWA/core/storage"
)

func testKeyValueStore(t *testing.T, s storage.KeyValueStore) {
	key := []byte("foo")
	val := []byte("bar")

	// 1. Get non-existent
	_, err := s.Get(key)
	if !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// 2. Put & Get
	if err := s.Put(key, val); err != nil {
		t.Fatalf("failed to put key: %v", err)
	}

	got, err := s.Get(key)
	if err != nil {
		t.Fatalf("failed to get key: %v", err)
	}
	if !bytes.Equal(got, val) {
		t.Fatalf("value mismatch: expected %s, got %s", val, got)
	}

	// 3. Has
	has, err := s.Has(key)
	if err != nil || !has {
		t.Fatalf("expected Has to be true, got %v, err: %v", has, err)
	}

	// 4. Delete
	if err := s.Delete(key); err != nil {
		t.Fatalf("failed to delete key: %v", err)
	}

	has, err = s.Has(key)
	if err != nil || has {
		t.Fatalf("expected Has to be false after delete, got %v", has)
	}
}

func TestMemoryStore(t *testing.T) {
	s := storage.NewMemoryStore()
	defer s.Close()
	testKeyValueStore(t, s)
}

func TestLevelDBStore(t *testing.T) {
	tempDir := filepath.Join(os.TempDir(), "chainrwa_test_db")
	_ = os.RemoveAll(tempDir)
	defer os.RemoveAll(tempDir)

	s, err := storage.NewLevelDBStore(tempDir)
	if err != nil {
		t.Fatalf("failed to initialize LevelDBStore: %v", err)
	}
	defer s.Close()

	testKeyValueStore(t, s)
}
