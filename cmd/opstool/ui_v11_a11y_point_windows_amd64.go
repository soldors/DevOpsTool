package main

import (
	"math"
	"syscall"
)

var uiaPointCallback uintptr

func uiaPointThunkAddress() uintptr

func uiaPointAddress() uintptr {
	uiaPointCallback = syscall.NewCallback(func(this *uiaInterface, x, y uintptr, out **uiaInterface) uintptr {
		return uiaPoint(this, math.Float64frombits(uint64(x)), math.Float64frombits(uint64(y)), out)
	})
	return uiaPointThunkAddress()
}
