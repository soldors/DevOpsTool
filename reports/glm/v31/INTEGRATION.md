# v31 GLM · INTEGRATION

## 包间接力

| 包 | start | end | 状态 |
| --- | --- | --- | --- |
| G31-01 | v31-baseline | v31-G31-01-end | 27 PASS |
| G31-02 | G31-01-end | v31-G31-02-end | 全 PASS |
| G31-03 | G31-02-end | v31-G31-03-end | 全 PASS |
| G31-04 | G31-03-end | v31-G31-04-end | 全 PASS |
| G31-05 | G31-04-end | v31-G31-05-end | PARTIAL（前台/目标机缺项） |

## 测试
`go test ./... -count=1` → 15 包 ok 0 失败
`go vet ./...` → 0
