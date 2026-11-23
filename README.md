# OpsTool

OpsTool 使用 Win32 GDI 自绘工作台和 Scintilla 编辑器，默认以浅色两栏呈现 SQL 演示数据。通过 `-live` 使用 PostgreSQL 只读工作流、HTTP API、SSH 终端、SFTP 文件浏览与下载，以及本地审计。

正式工作台的开发范围、验收条目、界面规范和可点击原型见 [开发交接](docs/README.md)。

Agent 从 [开发指南](AGENT.md) 了解项目约定、代码入口和 DevTools 参考路径。

## 启动与验证

1. 双击 `dist/long-run-v11/OpsTool-Demo-x64.exe` 查看工作台演示。32 位系统使用同目录的 x86 版，Win7 使用该目录下的 `win7` 候选包。窗口在显示器工作区内居中启动。拖动左侧产品名或顶栏空白处可以移动窗口，双击可以最大化或还原。
2. 用 `Ctrl+Tab` 切换查询。按 `F5` 或 `Ctrl+Enter` 运行选中的单条语句，未选中文本时运行光标所在语句。
3. 缩小窗口，检查执行目标、结果区和状态栏。点选对象树时，核对当前标签的执行目标保持独立。

标准包和 Win7 测试包双击都使用自绘 GDI 界面。`-render d2d` 打开独立的 XCGUI 兼容性演示。

```powershell
.\dist\long-run-v4-smoothing\OpsTool-Demo-x64.exe -render gdi
.\dist\long-run-v4-smoothing\OpsTool-Demo-x64.exe -live
```

进入真实模式后，在「资产」中新建 PostgreSQL 连接，使用经授权的低权限只读账号。生产资产启用 `verify-full`。测试连接后保存，再由「打开查询」或工具栏连接入口绑定目标。连接、DPAPI 凭据、API 配置与本地历史保存在 `%LOCALAPPDATA%\OpsTool\workbench`，测试时可以通过 `-data-dir` 指定独立目录。

API 支持匿名请求及 Bearer、Basic、API Key 三种认证方式。SSH 主机使用已有凭据引用，首次连接需要人工核对指纹，指纹变更会阻断连接。SFTP 下载到已有文件时必须确认覆盖。 [第 51–80 轮联合评审](tasks/long-run-v3/integration-review.md)

第 81–110 轮更新了工作台视觉样式和 API 导航。SQL 表格按列内容与可见空间排版，API 详情使用请求已采集的计时。 [视觉联审与六模块截图](tasks/long-run-v4/integration-review.md)

实验性 UIA 子树和控件动作可通过 GDI 启动参数 `-uia-experimental` 启用，默认关闭。已验证外部客户端可枚举导航和 SQL 控件，并调用导航及 Demo 查询运行、取消。

## 从源码构建

```powershell
.\scripts\build.ps1
```

集成后的模块依赖要求 Go 1.26。构建脚本关闭 CGO，生成 `amd64` 和 `386` 两个独立的 EXE。构建 Win7 测试包时使用 `-Win7`，通过 `-GoExe` 指定与目标镜像补丁级别匹配的 [XTLS/go-win7 SDK](https://github.com/XTLS/go-win7#compatibility)。

```powershell
.\scripts\build.ps1 -Win7 -GoExe 'C:\SDK\go-win7\bin\go.exe'
```

Win7 测试包输出到 `dist/win7`。双击后打开原生 GDI 工作台。手测使用已更新的 Win7 SP1，DLL 加载需要 KB2533623 提供的功能。Win7 兼容性以目标镜像上的实测为准。 [微软 DLL 加载说明](https://learn.microsoft.com/en-us/windows/win32/api/libloaderapi/nf-libloaderapi-loadlibraryexw)

`-smoke` 会检查两个编辑区的 SQL 高亮，切换两个标签，并验证 3,000 次后台回调的线程归属。GDI 模式还会检查工具栏和状态栏的可见性及尺寸。以下命令从源码运行，便于直接查看输出和退出码。

```powershell
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -smoke -render d2d
```

DLL 嵌入对应架构的 EXE，运行时校验并释放到 `%LOCALAPPDATA%\OpsTool\runtime`。编辑器 DLL 来自 SciTE 4.4.6 的 [64 位归档](https://www.scintilla.org/wscite446.zip)和 [32 位归档](https://www.scintilla.org/wscite32_446.zip)。随产物提供 `THIRD_PARTY_NOTICES.txt`。
