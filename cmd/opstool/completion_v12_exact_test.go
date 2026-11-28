package main

import (
	"testing"

	"opstool/internal/core/sqltext"
)

func TestV12ExactMatchHidesPopup(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	view := &sqlCompletionView{session: s, pane: pane, text: "where",
		ctx: sqltext.CompletionContext{Prefix: "where", Start: 0, End: 5, Caret: 5}}
	view.labels = []string{"WHERE  ·  关键字"}
	view.items = map[string]sqltext.CompletionItem{"WHERE  ·  关键字": {Name: "WHERE", Kind: sqltext.CompletionKeyword}}
	d.showCompletionPopup(view)
	if d.completionPopup.open {
		t.Fatal("唯一候选与输入完全一致时不应弹出")
	}
}
