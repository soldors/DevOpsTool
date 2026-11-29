package main

import "opstool/internal/core/browse"

func browseEntryTable() browse.ExplorerEntry {
	return browse.ExplorerEntry{Kind: browse.ExplorerTable, Schema: "public", Name: "biz_visit_info"}
}
