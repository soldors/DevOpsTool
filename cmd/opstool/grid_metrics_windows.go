package main

// grid_metrics_windows.go · 结果集行号列宽与高 DPI 文本留白。

import (
	"math"
	"strconv"
)

// calcRowNumColWidth 按最大行号位数计算冻结 # 列宽度，避免 4/6 位数被截断。
func calcRowNumColWidth(rowCount int, dpiScale float64) int {
	if rowCount < 1 {
		rowCount = 1
	}
	digits := len(strconv.Itoa(rowCount))
	if digits < 3 {
		digits = 3
	}
	// 8px/位 + 18px 左右内边距；100% DPI 下 4 位=50px、6 位=66px。
	w := float64(digits*8+18) * dpiScale
	if w < 40*dpiScale {
		w = 40 * dpiScale
	}
	return int(math.Round(w))
}

func visibleColumnRange(offsets []int64, scrollX int64, viewW int64) (first, last int) {
	if len(offsets) < 2 || viewW <= 0 {
		return 0, 0
	}
	n := len(offsets) - 1
	first = searchFirstColumn(offsets, scrollX)
	last = first
	for last < n && offsets[last] < scrollX+viewW {
		last++
	}
	return first, last
}

func searchFirstColumn(offsets []int64, scrollX int64) int {
	lo, hi := 0, len(offsets)-1
	for lo < hi {
		mid := (lo + hi) / 2
		if offsets[mid+1] > scrollX {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return lo
}
