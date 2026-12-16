// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

package localstore

import (
	"errors"
	"sync"
)

// ErrKeyUnavailable means the host did not provide a usable key source.
var ErrKeyUnavailable = errors.New("localstore: no key provider available")

// KeyProvider supplies long-lived symmetric keys to local encryption code.
// Native bindings should inject a platform keystore implementation (Windows
// DPAPI, macOS/iOS Keychain, Android Keystore, Linux Secret Service). The
// default native file provider is a documented downgrade.
type KeyProvider interface {
	GetKey(name string) ([]byte, error)
}

var (
	keyProviderMu       sync.RWMutex
	keyProviderOverride KeyProvider
)

// SetKeyProvider installs a platform keystore backed key source. Passing nil
// restores the platform default.
func SetKeyProvider(kp KeyProvider) {
	keyProviderMu.Lock()
	keyProviderOverride = kp
	keyProviderMu.Unlock()
}
