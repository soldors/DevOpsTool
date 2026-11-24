# G8 · 资产分类筛选和详情回焦 · RESULT

Status: PASS

Evidence: INJECT|checks/G8-run.log

## 结论

- **同名不同 ID 去歧义（UI 级）**：同名资产双卡展示标签唯一（#N 去歧义），kind=sql 筛选收敛 1 卡。资产 store 按 G515 拒绝重名（保存同名第二记录报 `连接名称已存在`），展示层去歧义语义据此限定在 UI 断言。
- **真实资产库筛选作用域**：env=prod → 仅生产记录 nv17-g8-1；host 片段搜索 `127.0.0.2` → 仅 nv17-g8-2；筛选互不越界。
- **打开的详情身份**：editLiveConnection("nv17-g8-1") → 详情 ID 一致、字段载入（host=127.0.0.1）。
- **编辑回环**：db 改 orders-v2 → saveLiveConnection 异步落盘 → store 读回一致；同前缀另一资产（nv17-g8-2）零波及。
- **返回滤镜与键盘回落**：重载后 env=prod 仍收敛 1 卡且身份/db 一致，命中区重新注册（focus 可达）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV17G8AssetFilterDetailFocus' -v` → exit 0（见证据日志）。

## 补测条件

无（连接测试行为按任务书仅引用现有证据 v15-G6；鼠标点击/Tab 实拍属既有前台缺项，键盘回落以命中区注册为证据）。
