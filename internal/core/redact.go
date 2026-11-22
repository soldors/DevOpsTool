package core

import "strings"

// Redact 返回固定掩码；日志与界面展示一律使用它。
func Redact() string { return "******" }

// Scrub 把文本中出现的任何秘密值替换为掩码。
// 服务在拼装错误文案、连接串或日志前必须调用。
// 长度小于 3 的值不参与替换，避免误伤普通文本。
func Scrub(text string, secretSets ...map[string]string) string {
	for _, fields := range secretSets {
		for _, v := range fields {
			if len(v) < 3 {
				continue
			}
			text = strings.ReplaceAll(text, v, Redact())
		}
	}
	return text
}

// ScrubError 对底层错误的文本做脱敏，返回可安全记录的包装错误。
// Unwrap 保留原始错误供诊断；Error() 输出已脱敏。
func ScrubError(err error, secretSets ...map[string]string) error {
	if err == nil {
		return nil
	}
	return &scrubWrapper{text: Scrub(err.Error(), secretSets...), orig: err}
}

type scrubWrapper struct {
	text string
	orig error
}

func (w *scrubWrapper) Error() string { return w.text }
func (w *scrubWrapper) Unwrap() error { return w.orig }
