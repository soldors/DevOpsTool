# V902 · 集成契约

## 范围
start `v9-V902-start` → end `v9-V902-end`；产品代码零改动（验证主导包）。

## 文件
`ui_v9_modules_api_windows_test.go` 新增（10 回归）；`reports/glm/v9/V902/**`

## 接线
沿用 v8 已接通入口（api-pkey/pval/pdel/padd dispatch、打字路由）。
无新增共享字段/动作。

## 复验
`go test ./cmd/opstool/ -run "TestV902|TestV802|TestV602" -v`
