package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

type apiRunReport struct {
	label, reason string
	start, end    time.Time
	rows          []apiRunRow
}
type apiRunRow struct {
	timing               []apiTiming
	name, status, reason string
	code, passed, checks int
	elapsed              time.Duration
	window               apiTimeWindow
}

func (b *apiBatchState) record(status, reason string, r *apiResponse) {
	if b.cursor >= len(b.order) {
		return
	}
	row := apiRunRow{name: b.order[b.cursor].name, status: status, reason: reason}
	if r != nil {
		row.code, row.elapsed, row.window = r.code, r.elapsed, r.window
		row.timing = append([]apiTiming(nil), r.timing...)
		row.checks = len(r.assertResults)
		for _, x := range r.assertResults {
			if x.Pass {
				row.passed++
			}
		}
		if row.status == "失败" {
			switch {
			case r.errKind != "":
				row.reason = map[string]string{"timeout": "超时", "network": "网络错误", "cert": "证书错误", "invalid": "请求无效", "failed": "发送失败", "canceled": "取消"}[r.errKind]
			case row.passed < row.checks:
				row.reason = "断言或提取失败"
			default:
				row.reason = "HTTP 状态"
			}
		}
	}
	b.report.rows = append(b.report.rows, row)
}
func (r apiRunReport) summary() string {
	var ok, failed, skip int
	var times []time.Duration
	for _, row := range r.rows {
		switch row.status {
		case "成功":
			ok++
		case "失败":
			failed++
		default:
			skip++
		}
		if row.elapsed > 0 {
			times = append(times, row.elapsed)
		}
	}
	s := fmt.Sprintf("成功 %d · 失败 %d · 未完成 %d", ok, failed, skip)
	if len(times) > 0 {
		sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
		s += fmt.Sprintf(" · P95 %.1f ms", float64(times[(95*len(times)-1)/100])/1e6)
	}
	return s
}
func reportCell(v string) string {
	s := strings.TrimLeftFunc(v, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) || c == '\ufeff' })
	if len(s) > 0 && strings.ContainsAny(s[:1], "=+-@") {
		return "'" + v
	}
	return v
}
func (r apiRunReport) csv() []byte {
	var buf bytes.Buffer
	buf.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	stages := []string{"DNS", "TCP", "TLS", "发送", "等待", "读取", "首字节累计"}
	header := []string{"集合", "批次时间", "序号", "请求名", "结果", "状态码", "耗时(ms)", "通过断言", "全部断言", "说明", "请求开始", "请求结束"}
	for _, stage := range stages {
		header = append(header, stage+"(ms)")
	}
	w.Write(header)
	for i, row := range r.rows {
		code, ms := "", ""
		if row.code > 0 {
			code = itoa(row.code)
		}
		if row.elapsed > 0 {
			ms = fmt.Sprintf("%.3f", float64(row.elapsed)/1e6)
		}
		fields := []string{reportCell(r.label), r.start.Format(time.RFC3339), itoa(i + 1), reportCell(row.name), row.status, code, ms, itoa(row.passed), itoa(row.checks), row.reason, reportTime(row.window.start), reportTime(row.window.end)}
		for _, stage := range stages {
			val := ""
			for _, t := range row.timing {
				if t.label == stage {
					val = fmt.Sprintf("%.3f", float64(t.duration)/1e6)
					break
				}
			}
			fields = append(fields, val)
		}
		w.Write(fields)
	}
	w.Flush()
	return buf.Bytes()
}
func reportTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339Nano)
}

func apiMarkdownCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\n", "<br>")
	s = strings.ReplaceAll(s, "|", "\\|")
	return s
}

// markdown 输出适合贴入工单/飞书/钉钉的批量运行摘要；只含名称、状态与计数，不含凭据或响应正文。
func (r apiRunReport) markdown() string {
	ok, failed, skipped := 0, 0, 0
	var times []time.Duration
	for _, row := range r.rows {
		switch row.status {
		case "成功":
			ok++
		case "失败":
			failed++
		default:
			skipped++
		}
		if row.elapsed > 0 {
			times = append(times, row.elapsed)
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	p95 := "—"
	if len(times) > 0 {
		p95 = fmt.Sprintf("%.1f ms", float64(times[(95*len(times)-1)/100])/1e6)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# API 批量运行报告：%s\n\n", apiMarkdownCell(r.label))
	fmt.Fprintf(&b, "- 执行时间：%s ~ %s\n", r.start.Format("2006-01-02 15:04:05"), r.end.Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "- 汇总：通过 %d · 失败 %d · 跳过 %d · P95 %s\n\n", ok, failed, skipped, p95)
	b.WriteString("| 请求名 | 状态 | HTTP 状态码 | 断言通过数 | 耗时 | 失败原因 |\n")
	b.WriteString("| --- | --- | ---: | ---: | ---: | --- |\n")
	for _, row := range r.rows {
		code := ""
		if row.code > 0 {
			code = fmt.Sprintf("%d", row.code)
		}
		elapsed := ""
		if row.elapsed > 0 {
			elapsed = fmt.Sprintf("%.1f ms", float64(row.elapsed)/1e6)
		}
		checks := fmt.Sprintf("%d/%d", row.passed, row.checks)
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n",
			apiMarkdownCell(row.name), apiMarkdownCell(row.status), code, checks, elapsed, apiMarkdownCell(row.reason))
	}
	return b.String()
}
