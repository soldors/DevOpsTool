package main

// export_stream_windows.go · 表/视图全表流式导出（CSV/XLSX/INSERT SQL）。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/mysql"
	"opstool/internal/adapters/oracle"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
)

// streamTableColumns 先取列名（WHERE 1=0）再流式读取数据，避免全表进内存。
func (d *nativeWindow) exportTableStream(n *explorerNode, format string) {
	if n == nil || d.live == nil {
		return
	}
	rec, ok := d.live.assets.Get(core.AssetID(n.asset))
	if !ok {
		d.setToast("连接不存在")
		return
	}
	target := rec.Target()
	if n.entry.Database != "" {
		target.Database = n.entry.Database
	}
	dialect := sqlident.Normalize(string(target.Driver))
	qualified := sqlident.QuoteQualified(dialect, n.entry.Schema, n.entry.Name)
	baseSQL := "SELECT * FROM " + qualified
	ext := ".csv"
	switch format {
	case "export-xlsx":
		ext = ".xlsx"
	case "export-insert":
		ext = ".sql"
	}
	path := d.saveFileDialog("导出数据", n.entry.Name+ext)
	if path == "" {
		return
	}
	secrets, err := d.live.creds.Resolve(context.Background(), rec.CredentialRef)
	if err != nil {
		d.setToast("无法读取连接凭据")
		return
	}
	d.setToast("正在流式导出 " + n.entry.Name + " …")
	go func() {
		ctx, cancel := context.WithCancel(d.live.ctx)
		defer cancel()
		var rowsFn func(cols []string, row []string) error
		var count int
		var header []string
		var fileErr error
		openStream := func(fn func([]string, []string) error) (int, error) {
			switch target.Driver {
			case core.DriverMSSQL:
				a := mssql.New()
				defer a.Close()
				return a.StreamQuery(ctx, target, secrets, baseSQL, fn)
			case core.DriverMySQL:
				return mysql.New().StreamQuery(ctx, target, secrets, baseSQL, fn)
			case core.DriverOracle:
				return oracle.New().StreamQuery(ctx, target, secrets, baseSQL, fn)
			default:
				a := postgres.New()
				defer func() { _ = a.Close(context.Background()) }()
				return a.StreamQuery(ctx, target, secrets, baseSQL, fn)
			}
		}
		switch format {
		case "export-csv":
			f, ferr := os.Create(path)
			if ferr != nil {
				fileErr = ferr
				break
			}
			w := datatransfer.NewCSVWriter(f, ',', true)
			rowsFn = func(cols []string, row []string) error {
				if header == nil {
					header = append([]string(nil), cols...)
					if err := w.WriteRow(header); err != nil {
						return err
					}
				}
				return w.WriteRow(row)
			}
			count, fileErr = openStream(rowsFn)
			if fileErr == nil {
				fileErr = w.Flush()
			}
			f.Close()
		case "export-xlsx":
			header, fileErr = d.streamHeader(ctx, target, secrets, dialect, qualified, baseSQL)
			if fileErr == nil {
				fileErr = datatransfer.WriteXLSXStream(path, n.entry.Name, header, func(emit func([]string) error) error {
					_, serr := openStream(func(_ []string, row []string) error { return emit(row) })
					return serr
				})
				if fileErr == nil {
					count, _ = d.countRows(ctx, target, secrets, baseSQL)
				}
			}
		case "export-insert":
			header, fileErr = d.streamHeader(ctx, target, secrets, dialect, qualified, baseSQL)
			if fileErr == nil {
				f, ferr := os.Create(path)
				if ferr != nil {
					fileErr = ferr
					break
				}
				buf := make([][]string, 0, 500)
				flush := func() error {
					for _, stmt := range datatransfer.BuildInsertBatches(dialect, n.entry.Schema, n.entry.Name, header, buf, datatransfer.BatchRowsForParams(len(header), dialect, 100)) {
						if _, err := f.WriteString(stmt); err != nil {
							return err
						}
					}
					buf = buf[:0]
					return nil
				}
				count, fileErr = openStream(func(_ []string, row []string) error {
					buf = append(buf, append([]string(nil), row...))
					if len(buf) >= 500 {
						return flush()
					}
					return nil
				})
				if fileErr == nil {
					fileErr = flush()
				}
				f.Close()
			}
		}
		name := filepath.Base(path)
		d.postToUI(func() {
			if fileErr != nil {
				d.setToast("导出失败：" + fileErr.Error())
				return
			}
			msg := fmt.Sprintf("已导出 %d 行", count)
			if st, err := os.Stat(path); err == nil {
				msg = fmt.Sprintf("已导出 %d 行到 %s（%.1f KB）", count, name, float64(st.Size())/1024)
			}
			d.showFolderConfirm(path, msg)
		})
	}()
}

func (d *nativeWindow) streamHeader(ctx context.Context, target core.Target, secrets core.Secrets, dialect, qualified, baseSQL string) ([]string, error) {
	var header []string
	metaSQL := baseSQL + " WHERE 1 = 0"
	switch target.Driver {
	case core.DriverMSSQL:
		a := mssql.New()
		defer a.Close()
		_, err := a.StreamQuery(ctx, target, secrets, metaSQL, func(cols []string, _ []string) error {
			header = append([]string(nil), cols...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	case core.DriverMySQL:
		_, err := mysql.New().StreamQuery(ctx, target, secrets, metaSQL, func(cols []string, _ []string) error {
			header = append([]string(nil), cols...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	case core.DriverOracle:
		_, err := oracle.New().StreamQuery(ctx, target, secrets, metaSQL, func(cols []string, _ []string) error {
			header = append([]string(nil), cols...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	default:
		a := postgres.New()
		defer func() { _ = a.Close(context.Background()) }()
		_, err := a.StreamQuery(ctx, target, secrets, metaSQL, func(cols []string, _ []string) error {
			header = append([]string(nil), cols...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if header == nil {
		return nil, fmt.Errorf("无法读取表 %s 的列信息", qualified)
	}
	return header, nil
}

func (d *nativeWindow) countRows(ctx context.Context, target core.Target, secrets core.Secrets, baseSQL string) (int, error) {
	countSQL := "SELECT COUNT(1) FROM (" + baseSQL + ") opstool_count"
	var n int
	switch target.Driver {
	case core.DriverMSSQL:
		a := mssql.New()
		defer a.Close()
		_, err := a.StreamQuery(ctx, target, secrets, countSQL, func(_ []string, row []string) error {
			if len(row) > 0 {
				fmt.Sscan(strings.TrimSpace(row[0]), &n)
			}
			return nil
		})
		return n, err
	case core.DriverMySQL:
		_, err := mysql.New().StreamQuery(ctx, target, secrets, countSQL, func(_ []string, row []string) error {
			if len(row) > 0 {
				fmt.Sscan(strings.TrimSpace(row[0]), &n)
			}
			return nil
		})
		return n, err
	case core.DriverOracle:
		_, err := oracle.New().StreamQuery(ctx, target, secrets, countSQL, func(_ []string, row []string) error {
			if len(row) > 0 {
				fmt.Sscan(strings.TrimSpace(row[0]), &n)
			}
			return nil
		})
		return n, err
	default:
		a := postgres.New()
		defer func() { _ = a.Close(context.Background()) }()
		_, err := a.StreamQuery(ctx, target, secrets, countSQL, func(_ []string, row []string) error {
			if len(row) > 0 {
				fmt.Sscan(strings.TrimSpace(row[0]), &n)
			}
			return nil
		})
		return n, err
	}
}

var _ = time.Second
