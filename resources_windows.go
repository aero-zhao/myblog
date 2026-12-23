package main

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

var getSystemTimes = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemTimes")

func cpuTimes() (total, idle uint64) {
	var kernel, user uint64
	ok, _, _ := getSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if ok == 0 {
		return 0, 0
	}
	return kernel + user, idle
}
func diskUsage(path string) (total, used, free int64, ok bool) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	var available, size, left uint64
	if windows.GetDiskFreeSpaceEx(name, &available, &size, &left) != nil {
		return
	}
	return int64(size), int64(size - left), int64(available), true
}
