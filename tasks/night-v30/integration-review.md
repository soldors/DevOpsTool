# night-v30 三线联审

派发基线 `e6ab5bb`，产品基线 `f210da4`，联审从集成线 `1155198` 开始。`review-status.ps1 -RequireReady` 核对 180 项，均为 READY。下表的 PASS 与 PARTIAL 来自各分支实际 RESULT，验收结果另外记录。

| 线路 | 来源 HEAD | PASS | PARTIAL | 本次采纳 |
| --- | --- | ---: | ---: | --- |
| Core | `6ef85e0` | 59 | 1 | 结果快照列数、时间精度、Windows CSV 提交及其回归 |
| GLM | `bb8796c` | 54 | 6 | 真实回环关窗与重开审计回归。SFTP 提前 EOF、短写及审计坏行恢复来自基线 |
| DeepSeek | `42037fd` | 47 | 13 | 重绘后焦点索引修复、按客户区原点计算布局及其回归 |

## 产品改动

- PostgreSQL 在短行尾部补 NULL，对多于字段定义的行返回分类错误。无时区时间戳保留微秒，带时区时间戳继续按 UTC 输出。嵌入式 PG16 真库复验了时间筛选、排序、CSV、取消重试及预览截断。
- Windows CSV 在支持的系统上通过 `FileRenameInfoEx` 提交已写完的临时文件。允许删除共享的读取句柄继续读旧字节，目标路径的新读取拿到完整新文件。目标被锁时保留原文件并清理临时文件。不支持扩展标志时沿用原重命名路径。Core 提出的无备份 `ReplaceFileW` 在错误 1176 时可能移除旧文件，因此改用本实现。两种架构分别执行了 300 轮新建、共享读取替换和目标占用保护回归。 [FILE_RENAME_INFO](https://learn.microsoft.com/en-us/windows/win32/api/winbase/ns-winbase-file_rename_info) · [ReplaceFileW 错误处理](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-replacefilew)
- 自绘焦点链收缩后将焦点索引限制在有效范围，保留鼠标选择结果行后无控件焦点的状态。客户区标题栏、状态栏、编辑器、结果区和提示按同一原点布局。回归比较相同尺寸在零原点和负原点的完整布局，并走鼠标选行、重绘、快捷键复制入口。

## GLM G58 与 G59

- G58 的归档候选保留在来源工作树。联审候选从提交后干净的集成源码生成，候选目录的清单记录源码 SHA、PE 架构、构建元数据、SHA256 与本机冒烟退出码。
- G59 来源补证所引用的断言直接调用传输管理器并回放审计记录。联审新增 `TestNight30G59CloseAuditsLiveTransfers`，由真实工作台路由发起 SSH 会话、SFTP 下载和慢 HTTP 请求。临时下载已有字节且请求已到服务端后，调用窗口关停与消息循环退出使用的后端清理入口，验证 HTTP 收到取消、SSH 会话归零、旧文件保持、零临时文件，且重开后 TransferID 和 HTTP 终态各一条。x64 连续 20 次通过，x86 定向回归通过。该用例覆盖关窗后端，实体 Alt+F4 保留为前台实测项。
- 共享键盘路由已有 `ssh-toggle`、`sftp-toggle`、`sftp-download` 的 Enter 分发。来源的逐字节中断建议保留供后续采用，本次回环夹具只增加有界输出等待，验证传输在途关停。

## 验收与待实机

- 全量 `go test -count=1 ./...`、普通和 `live` 标签的 `go vet`、x64/x86 定向回归、PG16 真库联验全部通过。
- GLM G46–G51、DeepSeek 的 13 个 PARTIAL 依原报告保留，涉及独立 Win7/Win10/Win11，真实中文输入法、异 DPI、RDP、Narrator、前台原生对话框和物理快捷键等。当前机验证与目标机结果分别记录。
- 审定代码与针对性回归纳入本地集成线，三条原分支和完整证据保留供追溯。日间收件与历史路线见 [主分支路线对账](../integration-reconciliation.md)。

## Core 补验（2026-11-25）

- C44 在产品源码 `72a3530` 上由 Codex 补验为 PASS。发现本机已安装 PostgreSQL 15.3 的独立二进制，与本地缓存的 16.3 在各自临时回环实例对照。两版的类型映射、时间精度、NULL 与空串、只读状态、截断和排序一致，142 字节的 CSV 哈希相同。原来源分支的 PARTIAL 保留为交接时点记录，Core 集成验收为 60 PASS。
- C45 在同一产品源码上复跑 Windows amd64 四包 race，`result`、`export`、`sqltext` 和 PostgreSQL 适配器均通过，覆盖集成线采用的 CSV 实现。
- 可复跑夹具和日志保存在项目根的 `.cache/night-v30/c44-integration/` 与 `.cache/night-v30/c45-integration/`。本次补验只更新联审记录，四份候选继续对应源码 `72a3530`。
