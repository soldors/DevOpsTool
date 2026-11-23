# OpsTool v13 联合评审 · 2026-11-24

任务基线 `cf16dfc`，产品起点 `68f32bd`。DeepSeek `f1b85f4` 和 GLM `dc3ac70` 在 `1e26722` 合入隔离联调工作树。产品行为沿用 v12，本轮维护回归、验收证据及候选包。

## 收件

| 包 | 实际标签起止 | 核对结果 |
| --- | --- | --- |
| V1301 | cf16dfc → 2fb67d2 | 35 PASS / 15 PARTIAL |
| V1303 | 2fb67d2 → 4f5ba3b | 45 PASS / 5 PARTIAL |
| V1305 | 4f5ba3b → cb6762a | 41 PASS / 9 PARTIAL |
| V1307 | cb6762a → afb139f | 44 PASS / 6 PARTIAL |
| V1309 | afb139f → 203fc67 | 48 PASS / 2 PARTIAL |
| V1311 | 203fc67 → 73786e4 | 43 PASS / 7 PARTIAL |
| V1313 | 73786e4 → 51884c5 | 49 PASS / 1 PARTIAL |
| V1315 | 51884c5 → f1b85f4 | 39 PASS / 11 PARTIAL |
| V1302 | cf16dfc → dc3ac70 | 单个证据 SHA，范围包含其他包 |
| V1304 | dc3ac70 → dc3ac70 | 起止相同 |
| V1306 | dc3ac70 → dc3ac70 | 起止相同 |
| V1308 | dc3ac70 → dc3ac70 | 起止相同 |
| V1310 | dc3ac70 → dc3ac70 | 起止相同 |
| V1312 | dc3ac70 → dc3ac70 | 起止相同 |
| V1314 | dc3ac70 → dc3ac70 | 起止相同 |
| V1316 | dc3ac70 → dc3ac70 | 起止相同 |

DeepSeek 八包均通过收件结构检查，原始台账 344 PASS、56 PARTIAL。GLM 八包均为 `REVIEW_GAP`，400 行的证据字段引用相同提交 `1bf8e3d` 且缺路径和层级，后七包的实际 start 与报告表格不同。原报 400 PASS 无法逐轮确认，整线联合收件退出 1。原始台账、标签和分支均保留，联调副本规范了 DeepSeek 证据文本的行尾。

## 集成复核

- GLM 的实际源码差异为一个测试文件。联调修订为七项定向回归。API 和资产从真实磁盘读回，受保护发送在缺引用时核查回环收包数为零，SSH 记录会话代次和邻居焦点，SFTP 读回覆盖同意/拒绝的实际文件，审计验证允许摘要及原始正文边界，关窗调用当前 `cancelWindowWork` 并核对回收。候选验证使用构建脚本、实际 EXE 和校验值。
- URL 点击 `apiURLEditAt`、键盘 `apiURLKeyDown`、下载对话框 `downloadDialogTarget` 和窗口销毁中的 `cancelWindowWork` 都已有现行调用路径。通过当前实现复测，共享路由没有新的产品源码差异。
- UIA 保持实验默认关，覆盖沿用现有导航和 SQL 控件。外部客户端核查默认、Invoke 和取消。Narrator/Inspect、可用性范围和默认启用依据目标环境验收。

## 验收与候选

| 项目 | 实测范围 |
| --- | --- |
| Go | 双架构全量测试，默认和 live 标签静态检查 |
| 真库 | PostgreSQL 16 回环 7 项，含宽表、CSV、取消重跑和写入拒绝 |
| UIA | 标准 x64/x86 外部客户端各三种场景 |
| 原生窗口 | GDI/D2D、浅深串行重绘、六模块键盘和模拟 DPI |
| 构建 | 标准与补丁 Go Win7 各 x64/x86，四包在本机 Win11 执行 GDI 冒烟 |

四个包位于工作区 `dist/long-run-v13`，含 `SHA256SUMS.txt`。独立 Win7 SP1、独立 Win10、真实 DPI/RDP/跨屏、真实中文 IME、读屏、系统剪贴板、原生另存为及授权外部主机仍需目标环境验证。
