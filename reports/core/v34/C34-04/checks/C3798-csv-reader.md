# C3798 · CSV 读回示例
读取导出文件时按 BOM + CRLF 处理：
```go
f, _ := os.Open(path)
r := csv.NewReader(f)
r.FieldsPerRecord = -1
records, err := r.ReadAll()
// records[0] 为表头（若 IncludeHeader），后续为数据行；
// encoding/csv 会自动剥离 CRLF，BOM 需 strings.TrimPrefix(records[0][0], "\ufeff")
```
NULL 与空串在文件中均为空字段；原值以 `Cell.Text` 写入，未经本地化。

