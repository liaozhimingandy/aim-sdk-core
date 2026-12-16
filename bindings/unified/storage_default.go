//go:build !js

package unified

import "aim/aim-sdk-core/storage"

// defaultStorage 在非 wasm 环境使用内存存储（平台可经 WithStorage 注入 SQLite 等实现）。
func defaultStorage() storage.Storage { return storage.NewMemory() }
