package storage_test

import (
	"testing"

	"aim/aim-sdk-core/storage"
	"aim/aim-sdk-core/storage/storagetest"
)

func TestMemoryContract(t *testing.T) {
	storagetest.RunContract(t, func(t *testing.T, clientID string) (storage.Storage, storage.Options) {
		return storage.NewMemory(), storage.Options{ClientID: clientID}
	})
}

func TestMemoryIsolation(t *testing.T) {
	storagetest.RunIsolation(t, func(t *testing.T, clientID string) (storage.Storage, storage.Options) {
		return storage.NewMemory(), storage.Options{ClientID: clientID}
	})
}
