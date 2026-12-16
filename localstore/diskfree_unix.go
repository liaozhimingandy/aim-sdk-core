// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build !windows && !js
// +build !windows,!js

package localstore

import "syscall"

// freeSpaceOnDisk reports the free bytes available on the filesystem holding
// dir. It uses statfs, which is available on every non-Windows native target.
func freeSpaceOnDisk(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}
