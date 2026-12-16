// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build js && wasm
// +build js,wasm

package localstore

// On Web there is no application data directory: the browser origin is the
// root and IndexedDB / OPFS provide the physical storage. Paths remain logical
// names used for diagnostics and for the IndexedDB / OPFS namespaces, which the
// JS bridge implements.
func DefaultRootDir() string { return AppDirName }

func DefaultCacheRootDir() string { return AppDirName + "/cache" }

func EnsureDirs(dirs ...string) error { return nil }

func fileExists(path string) bool { return false }
