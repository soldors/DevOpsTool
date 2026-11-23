package main

import (
	"math"
	"syscall"
)

func uiaPointAddress() uintptr {
	return syscall.NewCallback(func(this *uiaInterface, xlo, xhi, ylo, yhi uint32, out **uiaInterface) uintptr {
		x := math.Float64frombits(uint64(xhi)<<32 | uint64(xlo))
		y := math.Float64frombits(uint64(yhi)<<32 | uint64(ylo))
		return uiaPoint(this, x, y, out)
	})
}
