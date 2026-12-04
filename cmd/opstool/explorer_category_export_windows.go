package main

// explorer_category_export_windows.go · 分类定义导出 (.sql)。
//
// 只对已有可靠定义读取能力的方言/分类提供入口：冻结连接、库、Schema、分类
// 和当前筛选/排序，按页取完可见对象，再逐个读取定义；保留重载签名（OID +
// Signature）和触发器父对象身份。取消或失败时只写临时文件，绝不替换目标。

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/wapi/wutil"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/mysql"
	"opstool/internal/adapters/oracle"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/browse"
)

const categoryExportMaxBytes = 32 << 20

func categoryDefinitionReader(driver core.Driver) browse.ExplorerCatalogReader {
	switch driver {
	case core.DriverMSSQL:
		return mssql.New()
	case core.DriverMySQL:
		return mysql.New()
	case core.DriverOracle:
		return oracle.New()
	default:
		return postgres.New()
	}
}

func categoryExportFileName(kind browse.ExplorerKind) string {
	switch kind {
	case browse.ExplorerView:
		return "view-definitions.sql"
	case browse.ExplorerFunction:
		return "function-definitions.sql"
	case browse.ExplorerProcedure:
		return "procedure-definitions.sql"
	case browse.ExplorerTrigger:
		return "trigger-definitions.sql"
	case browse.ExplorerSequence:
		return "sequence-definitions.sql"
	case browse.ExplorerSynonym:
		return "synonym-definitions.sql"
	}
	return "category-definitions.sql"
}

// exportCategoryDefinitions 是菜单入口：保存对话框 + 后台冻结请求 + 原子落盘。
func (d *nativeWindow) exportCategoryDefinitions(n *explorerNode) {
	kind, ok := explorerCategoryKind(n)
	if !ok || !d.hasSQLExplorer() || d.live.creds == nil {
		d.setToast("请连接数据库以读取分类定义")
		return
	}
	scope := d.explorerCategoryScope(d.app.currentSession(), n)
	driver := d.explorerDriver(n.asset)
	if _, capable := explorerCategoryCapabilities(driver, kind); !capable {
		d.setToast("当前方言不支持导出该分类定义")
		return
	}
	record, found := d.live.assets.Get(core.AssetID(n.asset))
	if !found || scope.Database == "" {
		d.setToast("无法确认导出的数据库")
		return
	}
	request := n.request
	request.Kind = kind
	request.Parent = scope
	request.Search = strings.TrimSpace(n.request.Search)
	request.Descending = n.request.Descending

	target := record.Target()
	target.Database, target.ReadOnly = scope.Database, true
	path := wutil.SaveFileEx(wutil.OpenFileOption{
		HwndOwner: d.hwnd, Title: "导出本分类定义", DefFileName: categoryExportFileName(kind), DefExt: "sql",
		Filters: []string{"SQL 文件 (*.sql)", "*.sql"},
		Flags:   wapi.OFN_OVERWRITEPROMPT | wapi.OFN_PATHMUTEXIST | wapi.OFN_NOCHANGEDIR,
	})
	if path == "" {
		return
	}
	live := d.live
	reader := categoryDefinitionReader(driver)
	d.setToast("正在读取完整分页目录和分类定义…")
	go func() {
		ctx, cancel := context.WithTimeout(live.ctx, 3*time.Minute)
		defer cancel()
		secrets, err := live.creds.Resolve(ctx, target.CredentialRef)
		count := 0
		var skipped []string
		if err == nil {
			count, skipped, err = exportCategoryDefinitionsTo(ctx, reader, target, secrets, request, path)
		}
		d.postToUI(func() {
			if err != nil {
				d.setToast("导出中止，未替换目标文件：" + err.Error())
				return
			}
			message := fmt.Sprintf("已导出 %d 个对象的 %s 定义", count, explorerKindLabel(kind))
			if len(skipped) > 0 {
				message += fmt.Sprintf("；跳过 %d 个（%s）", len(skipped), strings.Join(firstReasons(skipped, 3), "；"))
			}
			d.setToast(message)
		})
	}()
}

func firstReasons(reasons []string, limit int) []string {
	if len(reasons) <= limit {
		return reasons
	}
	return reasons[:limit]
}

// exportCategoryDefinitionsTo 读取并原子写入；ctx 取消时返回错误且不触碰 path。
func exportCategoryDefinitionsTo(ctx context.Context, reader browse.ExplorerCatalogReader, target core.Target,
	secrets core.Secrets, request browse.ExplorerRequest, path string) (int, []string, error) {
	script, count, skipped, err := buildCategoryDefinitionScript(ctx, reader, target, secrets, request)
	if err != nil {
		return 0, skipped, err
	}
	if err := writeExplorerDefinition(path, script); err != nil {
		return 0, skipped, err
	}
	return count, skipped, nil
}

// buildCategoryDefinitionScript 冻结筛选/排序遍历全部分页，再逐对象读取定义。
func buildCategoryDefinitionScript(ctx context.Context, reader browse.ExplorerCatalogReader, target core.Target,
	secrets core.Secrets, request browse.ExplorerRequest) (string, int, []string, error) {
	if request.Kind == "" || request.Kind == browse.ExplorerTable {
		return "", 0, nil, fmt.Errorf("该分类不提供定义导出")
	}
	entries, err := collectStructureEntries(ctx, reader, target, secrets, request)
	if err != nil {
		return "", 0, nil, err
	}
	var b strings.Builder
	b.WriteString("-- OpsTool 分类定义导出\n")
	b.WriteString("-- 分类: " + explorerKindLabel(request.Kind) + "；筛选: " + request.Search + "；排序: ")
	if request.Descending {
		b.WriteString("名称降序\n")
	} else {
		b.WriteString("名称升序\n")
	}
	b.WriteString("-- 仅包含目录可见且当前账号可读取定义的对象；重载按 OID/签名分别保留。\n\n")
	seen := make(map[string]bool, len(entries))
	count := 0
	var skipped []string
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return "", 0, skipped, err
		}
		if entry.Kind != request.Kind {
			skipped = append(skipped, entry.Name+"（分类不符）")
			continue
		}
		key := fmt.Sprintf("%s|%s|%d|%s|%s", entry.Kind, entry.Name, entry.OID, entry.Signature, entry.Parent)
		if seen[key] {
			skipped = append(skipped, entry.Name+"（重复对象）")
			continue
		}
		seen[key] = true
		defs, _, err := reader.Explore(ctx, target, secrets,
			browse.ExplorerRequest{Kind: browse.ExplorerDefinition, Parent: entry}, core.Paging{Limit: 1})
		if err != nil {
			skipped = append(skipped, entry.Name+"（"+err.Error()+"）")
			continue
		}
		detail := ""
		if len(defs) > 0 {
			detail = strings.TrimSpace(defs[0].Detail)
		}
		if detail == "" {
			skipped = append(skipped, entry.Name+"（无可用定义）")
			continue
		}
		header := "-- " + explorerKindLabel(entry.Kind) + " " + entry.Name
		if entry.Signature != "" {
			header += "(" + entry.Signature + ")"
		}
		if entry.Parent != "" {
			header += " ON " + entry.Parent
		}
		block := header + "\n" + detail + "\n\n"
		if b.Len()+len(block) > categoryExportMaxBytes {
			return "", 0, skipped, fmt.Errorf("分类定义超过 32 MiB")
		}
		b.WriteString(block)
		count++
	}
	if count == 0 {
		return "", 0, skipped, fmt.Errorf("当前范围没有可导出的分类定义")
	}
	return b.String(), count, skipped, nil
}
