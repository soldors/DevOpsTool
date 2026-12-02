package main

// toColorRef 将 0xRRGGBB / 0xAARRGGBB 统一转为 Win32 COLORREF 的 0x00BBGGRR。
// Scintilla 的 SCI_*COLOR 接口同样要求 COLORREF；高 8 位 Alpha 必须丢弃。
func toColorRef(rgb uint32) uintptr {
	r := byte(rgb >> 16)
	g := byte(rgb >> 8)
	b := byte(rgb)
	return uintptr(uint32(r) | uint32(g)<<8 | uint32(b)<<16)
}
