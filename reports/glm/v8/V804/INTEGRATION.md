# V804 · 集成契约

## 文件
- `ui_v8_modules_sftp_download_windows_test.go` 新增：4 回环 E2E + 归属守卫回归。
- 产品代码零改动。

## 共享接线（Codex）
- `saveAnyFileDialog` 首部 hook（2 行）+ `overwriteConfirmHook`（可选）——见 checks/G593-injection.md。
- 接线后重跑 TestV804* + startDownload E2E。

## 复验顺序
1. TestV804*（回环字节/覆盖/取消/归属）2. V604/night 套件 3. 探针
