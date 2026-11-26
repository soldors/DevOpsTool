# D33-03 · INTEGRATION
- 改动文件：仅新增 `cmd/opstool/ui_v33_sql_{nav,copy,regen,hint,exportview,hist,slow,compat}_windows_test.go`；未改产品代码与共享入口。
- 跨线：CSV 写入契约归 Core（BOM/CRLF/转义/精度），本包读回断言与 v32 D3476/D3477 一致。
- 复跑：`go test ./cmd/opstool -run 'TestV33' -json -count=1`。
- 下一包 D33-04 从本包 end 继续。
