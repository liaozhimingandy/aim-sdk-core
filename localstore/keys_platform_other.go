// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build !windows
// +build !windows

package localstore

// platformKeyProvider returns nil on targets that need a mobile/binding bridge
// (macOS/iOS Keychain, Android Keystore, Linux Secret Service). Until that
// bridge calls SetKeyProvider the file provider is used, which is a documented
// security downgrade rather than keystore-grade protection.
func platformKeyProvider(paths *Paths) KeyProvider { return nil }
