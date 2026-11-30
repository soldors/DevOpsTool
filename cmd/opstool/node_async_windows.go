package main

// node_async_windows.go · 对象级异步元数据查询（参数、依赖、数据字典）。

import (
	"context"
	"fmt"
	"os"
	"strings"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// streamNodeRows 在后台用游标读取节点目标上的查询结果。
func (d *nativeWindow) streamNodeRows(ctx context.Context, n *explorerNode, query string, fn func(cols, row []string) error) error {
	if d.live == nil || n == nil {
		return fmt.Errorf("无活动连接")
	}
	rec, ok := d.live.assets.Get(core.AssetID(n.asset))
	if !ok {
		return fmt.Errorf("连接不存在")
	}
	target := rec.Target()
	if n.entry.Database != "" {
		target.Database = n.entry.Database
	}
	secrets, err := d.live.creds.Resolve(ctx, rec.CredentialRef)
	if err != nil {
		return err
	}
	if target.Driver == core.DriverMSSQL {
		a := mssql.New()
		defer a.Close()
		_, err := a.StreamQuery(ctx, target, secrets, query, fn)
		return err
	}
	a := postgres.New()
	defer func() { _ = a.Close(context.Background()) }()
	_, err = a.StreamQuery(ctx, target, secrets, query, fn)
	return err
}

// generateCallWithParams 查询真实参数并生成调用骨架。
func (d *nativeWindow) generateCallWithParams(n *explorerNode) {
	if n == nil {
		return
	}
	dialect := d.nodeDialect(n)
	sql := sqlident.ParameterSQL(dialect, n.entry.Schema, n.entry.Name)
	d.setToast("正在读取参数元数据…")
	go func() {
		var params []sqlident.Param
		err := d.streamNodeRows(d.live.ctx, n, sql, func(cols, row []string) error {
			p := sqlident.Param{}
			for i, c := range cols {
				if i >= len(row) {
					continue
				}
				lc := strings.ToLower(c)
				switch {
				case strings.Contains(lc, "name"):
					p.Name = row[i]
				case strings.Contains(lc, "type"):
					p.Type = row[i]
				case strings.Contains(lc, "output"), strings.Contains(lc, "mode"), strings.Contains(lc, "in_out"):
					p.Output = strings.Contains(strings.ToUpper(row[i]), "OUT")
				}
			}
			if p.Name != "" && p.Name != "@RETURN_VALUE" {
				params = append(params, p)
			}
			return nil
		})
		d.postToUI(func() {
			if err != nil {
				d.setToast("读取参数失败：" + err.Error())
				return
			}
			isProc := n.entry.Kind == browse.ExplorerProcedure
			text := sqlident.CallTemplate(dialect, n.entry.Schema, n.entry.Name, params, isProc)
			d.newExplorerQuery(n.asset, n.entry.Database, "调用 "+n.entry.Name, text)
			d.setToast(fmt.Sprintf("已生成调用骨架（%d 个参数）", len(params)))
		})
	}()
}

// dependencyRow 依赖项。
type dependencyRow struct {
	Type string
	Name string
}

type dependencyState struct {
	Active       bool
	Loading      bool
	Object       string
	ReferencedBy []dependencyRow
	DependsOn    []dependencyRow
	Message      string
}

// fetchDependencies 双向依赖并写入右侧详情栏。
func (d *nativeWindow) fetchDependencies(n *explorerNode) {
	if n == nil {
		return
	}
	d.deps = dependencyState{Active: true, Loading: true, Object: n.label}
	d.app.inspector = true
	d.relayout()
	d.invalidate()
	dialect := d.nodeDialect(n)
	queries := []string{
		sqlident.DependencySQL(dialect, n.entry.Schema, n.entry.Name, true),
		sqlident.DependencySQL(dialect, n.entry.Schema, n.entry.Name, false),
	}
	go func() {
		var referenced, depends []dependencyRow
		for i, q := range queries {
			err := d.streamNodeRows(d.live.ctx, n, q, func(cols, row []string) error {
				item := dependencyRow{}
				for j, c := range cols {
					if j >= len(row) {
						continue
					}
					lc := strings.ToLower(c)
					switch {
					case strings.Contains(lc, "schema"):
						item.Name = row[j] + "."
					case strings.Contains(lc, "name"):
						item.Name += row[j]
					case strings.Contains(lc, "type"):
						item.Type = row[j]
					}
				}
				if item.Name == "" {
					item.Name = strings.Join(row, " · ")
				}
				if i == 0 {
					referenced = append(referenced, item)
				} else {
					depends = append(depends, item)
				}
				return nil
			})
			if err != nil {
				d.postToUI(func() { d.setToast("依赖查询失败：" + err.Error()) })
				break
			}
		}
		d.postToUI(func() {
			d.deps.Loading = false
			d.deps.ReferencedBy = referenced
			d.deps.DependsOn = depends
			if len(referenced) == 0 && len(depends) == 0 {
				d.deps.Message = "未发现依赖关系（或当前账号无元数据权限）"
			}
			d.invalidate()
		})
	}()
}

// exportDictionaryCatalog 一次性从目录拉取数据字典并导出 CSV/Markdown。
func (d *nativeWindow) exportDictionaryCatalog(n *explorerNode) {
	if n == nil {
		return
	}
	path := d.saveFileDialog("导出数据字典", "数据字典.csv")
	if path == "" {
		return
	}
	dialect := d.nodeDialect(n)
	sql := sqlident.DictionarySQL(dialect, n.entry.Schema)
	d.setToast("正在拉取数据字典…")
	go func() {
		var rows []sqlident.DictionaryColumn
		err := d.streamNodeRows(d.live.ctx, n, sql, func(cols, row []string) error {
			item := sqlident.DictionaryColumn{}
			for i, c := range cols {
				if i >= len(row) {
					continue
				}
				lc := strings.ToLower(c)
				switch {
				case strings.Contains(lc, "schema"):
					item.Table = row[i] + "."
				case strings.Contains(lc, "table") && !strings.Contains(lc, "schema"):
					item.Table += row[i]
				case strings.Contains(lc, "column"):
					item.Column = row[i]
				case strings.Contains(lc, "type"):
					item.Type = row[i]
				case strings.Contains(lc, "null"):
					item.Nullable = row[i]
				case strings.Contains(lc, "default"):
					item.Default = row[i]
				case strings.Contains(lc, "comment"):
					item.Comment = row[i]
				}
			}
			rows = append(rows, item)
			return nil
		})
		d.postToUI(func() {
			if err != nil {
				d.setToast("读取数据字典失败：" + err.Error())
				return
			}
			var body string
			if strings.HasSuffix(strings.ToLower(path), ".md") {
				body = sqlident.FormatDictionaryMarkdown(rows)
			} else {
				body = sqlident.FormatDictionaryCSV(rows)
			}
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				d.setToast("写入失败：" + err.Error())
				return
			}
			d.setToast(fmt.Sprintf("已导出数据字典（%d 列）", len(rows)))
		})
	}()

}
