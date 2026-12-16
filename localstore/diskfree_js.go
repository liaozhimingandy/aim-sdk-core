// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build js
// +build js

package localstore

import "errors"

// freeSpaceOnDisk is unsupported on Web, where quota is managed by the browser.
func freeSpaceOnDisk(dir string) (int64, error) {
	return 0, errors.New("localstore: disk space unavailable on js")
}
