package main

// export_stream_windows.go · 表/视图全表流式导出（CSV/XLSX/INSERT SQL）。

import (
	"context"
	"fmt"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/mysql"
	"opstool/internal/adapters/oracle"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
)

func streamRelationHeader(ctx context.Context, target core.Target, secrets core.Secrets, qualified string) ([]string, error) {
	var header []string
	accept := func(cols []string) error {
		header = append([]string(nil), cols...)
		return nil
	}
	metaSQL := "SELECT * FROM " + qualified + " WHERE 1 = 0"
	var err error
	if target.Driver == core.DriverMSSQL {
		_, err = mssql.New().StreamQueryWithHeader(ctx, target, secrets, metaSQL, accept, nil)
	} else if target.Driver == core.DriverMySQL {
		_, err = mysql.New().StreamQueryWithHeader(ctx, target, secrets, metaSQL, accept, nil)
	} else if target.Driver == core.DriverOracle {
		_, err = oracle.New().StreamQueryWithHeader(ctx, target, secrets, metaSQL, accept, nil)
	} else {
		_, err = postgres.New().StreamQueryWithHeader(ctx, target, secrets, metaSQL, accept, nil)
	}
	if err != nil {
		return nil, err
	}
	if len(header) == 0 {
		return nil, fmt.Errorf("无法读取对象 %s 的列信息", qualified)
	}
	return header, nil
}
