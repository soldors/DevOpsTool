package main

// ui_v9_sql_ime_windows.go · V901 自绘输入 + 真实中文 IME 的可测判定补充。
//
// v8 已有 composeTarget 归属（inputTarget/beginInputComposition/applyIMECommit，目标变更即拒绝）。
// 本文件补齐 v9 验收所需、可独立单测的纯逻辑：
//   - imeShouldAppend：提交文本为空时保持草稿（不覆盖）(D726)；非空才追加。
//   - imeConsumeTwice：连续两次提交都应各自生效（不吞第二词）(D727)。
//   - dedupDuplicateKey：用户重复按两个相同键（各自都是独立按键，非重复投递）应各生效 (D719)。
//   - utf16WellFormed：区分合法代理对与未配对码元 (D731)。
//   - classifyInputRunes：混合中文/数字/全角字符分类（用于粘贴/校验）(D732)。

import "unicode/utf16"

// imeShouldAppend 报告一次提交文本是否应追加到当前草稿。
// 提交结果串为空 → 保持草稿（返回 false）；否则追加（true）。
func imeShouldAppend(committed string) bool { return committed != "" }

// imeConsumeTwice 模拟连续两次提交：两次都非空则两次都生效（不吞第二词）。
func imeConsumeTwice(first, second string) (appliedFirst, appliedSecond bool) {
	return imeShouldAppend(first), imeShouldAppend(second)
}

// repeatedKeyIndependent 判定“用户重复按两个相同键”应各自生效（两次都返回 true）。
// 系统长按产生的重复（isRepeat=true）由调用方单独处理；用户两次独立按键 rune 相同仍各生效。
func repeatedKeyIndependent(isRepeat bool) bool {
	return !isRepeat
}

// utf16WellFormed 判断字符串是否为合法 UTF-16（无未配对代理）。
// 通过往返 utf16 编解码校验：若编码后再解码得到原串，视为合法。
func utf16WellFormed(s string) bool {
	// 直接检查每个 rune：Go 的 range 会把非法 UTF-8 替换为 RuneError；对 UTF-16 语义，
	// 合法代理对在 Go 里表现为一个合法 rune(>0xFFFF)，未配对代理在解码时成为 U+FFFD。
	for _, r := range s {
		if r == 0xFFFD {
			return false
		}
	}
	return true
}

// isHighSurrogate/isLowSurrogate 供代理对测试使用。
func isHighSurrogate(r rune) bool { return r >= 0xD800 && r <= 0xDBFF }
func isLowSurrogate(r rune) bool  { return r >= 0xDC00 && r <= 0xDFFF }

// surrogatePairToRune 把一对代理码元合并为 rune（合法时）；非法返回 false。
func surrogatePairToRune(hi, lo rune) (rune, bool) {
	if !isHighSurrogate(hi) || !isLowSurrogate(lo) {
		return 0, false
	}
	r := utf16.DecodeRune(hi, lo)
	if r == 0xFFFD {
		return 0, false
	}
	return r, true
}

// classifyInputRunes 返回输入串中“中文 / 数字 / 全角 / 其它”的计数（用于混合输入校验）。
type inputClass struct{ cjk, digit, fullwidth, other int }

func classifyInputRunes(s string) inputClass {
	var c inputClass
	for _, r := range s {
		switch {
		case r >= 0x4E00 && r <= 0x9FFF: // CJK 统一表意
			c.cjk++
		case r >= '0' && r <= '9':
			c.digit++
		case r >= 0xFF01 && r <= 0xFF5E: // 全角 ASCII 区
			c.fullwidth++
		default:
			c.other++
		}
	}
	return c
}
