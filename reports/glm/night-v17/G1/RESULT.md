# G1 · API 环境变量预览与缺项门禁 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G1-run.log

## 结论

- (a) Demo 内存态：双环境切换预览跟随（{{base_url}} 按 activeEnv 解析为 t/p 域），缺失变量精确定位 `missing_var`。
- (b) Live 隔离回环（真实 httptest 127.0.0.1）：
  - 缺项发送 `{{missing_var}}/x` → sendAPI 正常入口 → sendLiveAPI → apicfg.FreezeRequest 拒绝未知变量（ErrInvalid）→ **服务器零收包**，UI 响应 errKind=`invalid`（零出站门禁成立）。
  - 补齐为 `{{base_url}}/orders` 重发 → 回环真实收包 `/orders`，响应 200 落 UI。
  - 切环境 e2 再发 → 预览跟随，收包次序 `[/orders, /orders]` 两条（回环收包次序验收件）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV17G1EnvVarPreviewAndGate' -v` → exit 0（见证据日志）。

## 观察值

- 缺项门控错误 errKind="invalid"（零出站，未到达服务器）。
- 回环收包路径序列 `[/orders, /orders]`，每次 sendAPI 恰一条请求。

## 补测条件

无（本项验收件全部覆盖：两套环境快照=内存态断言；回环收包次序、缺项前零收包=真实 httptest；来源提示不含秘密=门控错误只报变量键名）。
