// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build windows && !js
// +build windows,!js

package localstore

import (
	"golang.org/x/sys/windows"
)

// freeSpaceOnDisk reports the free bytes available to the current user on the
// volume that holds dir.
func freeSpaceOnDisk(dir string) (int64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return 0, err
	}
	return int64(free), nil
}
