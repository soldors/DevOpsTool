package main

import "strings"

// Only enabled rows belong to the URL. Parked rows live in the request draft,
// never in history, exports, or the outgoing request.
type apiPausedParam struct {
	row  apiParamRow
	slot int
	base string
}

func apiParamBase(url string) string {
	return strings.SplitN(strings.SplitN(url, "#", 2)[0], "?", 2)[0]
}
func (a *apiState) toggleParam(i int) {
	rows := apiParseParams(a.url)
	if i < 0 || i >= len(rows)+len(a.pausedParams) {
		return
	}
	if i < len(rows) {
		slot := i
		k := 0
		for k < len(a.pausedParams) && a.pausedParams[k].slot <= slot {
			slot++
			k++
		}
		a.pausedParams = append(a.pausedParams, apiPausedParam{})
		copy(a.pausedParams[k+1:], a.pausedParams[k:])
		a.pausedParams[k] = apiPausedParam{rows[i], slot, apiParamBase(a.url)}
		rows = append(rows[:i], rows[i+1:]...)
	} else {
		k := i - len(rows)
		v := a.pausedParams[k]
		if v.base != apiParamBase(a.url) {
			return
		}
		at := min(len(rows), max(0, v.slot-k))
		rows = append(rows, apiParamRow{})
		copy(rows[at+1:], rows[at:])
		rows[at] = v.row
		a.pausedParams = append(a.pausedParams[:k], a.pausedParams[k+1:]...)
	}
	a.url = apiApplyParams(a.url, rows)
	clampCaretAfterURLRewrite(a)
	a.editField = ""
	a.inputEdit = apiInputEdit{}
}

func (a *apiState) appendParams(text string) bool {
	if len(text) > 1<<20 {
		return false
	}
	rows := apiParseParams(a.url)
	start := len(rows)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		sep := "="
		if strings.Contains(line, "\t") {
			sep = "\t"
		}
		k, v, ok := strings.Cut(line, sep)
		k = strings.TrimSpace(k)
		if !ok || k == "" || strings.ContainsAny(v, "\t\r") || len(rows)-start >= 1000 {
			return false
		}
		rows = append(rows, apiParamRow{key: k, value: v})
	}
	if len(rows) == start {
		return false
	}
	a.url = apiApplyParams(a.url, rows)
	clampCaretAfterURLRewrite(a)
	a.requestRowFirst[0] = start
	a.inputEdit = apiInputEdit{}
	a.editField = ""
	return true
}
