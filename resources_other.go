//go:build !linux && !windows

package main

func cpuTimes() (uint64, uint64)                               { return 0, 0 }
func diskUsage(path string) (total, used, free int64, ok bool) { return diskUsageDF(path) }
