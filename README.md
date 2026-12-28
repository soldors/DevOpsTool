# OpsTool

OpsTool 使用 Win32 GDI 自绘工作台和 Scintilla 编辑器。启动时读取本机工作区的连接、API 配置、SSH 主机和审计记录。首次启动打开空白 SQL 标签。

正式工作台的开发范围、验收条目、界面规范和可点击原型见 [开发交接](docs/README.md)。

Agent 从 [开发指南](AGENT.md) 了解项目约定、代码入口和 DevTools 参考路径。

[WinUI 绘图框架](framework/winui/README.md) 在仓内独立维护，提供其他 Go 项目接入方法和可运行的折线图示例。从根目录运行 `.\scripts\test-winui.ps1` 验证独立模块。

## 启动与验证

工作台的版本显示在状态栏右侧。从源码可用 `go run ./cmd/opstool -version` 查看版本。

1. 双击对应架构的 EXE 打开工作台。窗口在显示器工作区内居中启动。拖动左侧产品名或顶栏空白处可以移动窗口，双击可以最大化或还原。
2. 用 `Ctrl+Tab` 切换查询。按 `F5` 或 `Ctrl+Enter` 运行选中的单条语句，未选中文本时运行光标所在语句。
3. 缩小窗口，检查执行目标、结果区和状态栏。点选对象树时，核对当前标签的执行目标保持独立。

在 SQL 左栏或「资产」中新建 PostgreSQL 或 SQL Server 连接，使用经授权的低权限账号。生产资产启用 `verify-full`。PostgreSQL 支持只读查询执行，SQL Server 支持对象浏览和生成预览 SQL 草稿。连接、DPAPI 凭据、API 配置与本地历史保存在 `%LOCALAPPDATA%\OpsTool\workbench`，可通过 `-data-dir` 指定独立目录。

点击顶栏齿轮打开「设置」，可在 6 个页面中调整外观、编辑器、查询与结果、SSH/SFTP、常规与存储及本机 Oracle。所有改动即时生效并保存；底部「恢复本页默认」需再次点击确认，「关闭 / Esc / ×」关闭设置窗而不回滚已生效的修改。偏好保存在 `%APPDATA%\OpsTool\settings.json`，可用 `-open settings` 直接打开设置窗口。

API 支持匿名请求及 Bearer、Basic、API Key 三种认证方式。SSH 主机使用已有凭据引用，首次连接需要人工核对指纹，指纹变更会阻断连接。SFTP 下载到已有文件时必须确认覆盖。 [第 51–80 轮联合评审](tasks/long-run-v3/integration-review.md)

第 81–110 轮更新了工作台视觉样式和 API 导航。SQL 表格按列内容与可见空间排版，API 详情使用请求已采集的计时。 [视觉联审与六模块截图](tasks/long-run-v4/integration-review.md)

实验性 UIA 子树和控件动作可通过 GDI 启动参数 `-uia-experimental` 启用，默认关闭。已验证外部客户端可枚举导航和 SQL 控件。

## 从源码构建

```powershell
.\scripts\build.ps1
```

构建默认输出到项目 `dist`，Win7 使用 `dist/win7`。多工作树可用 `git config --local opstool.projectDirectory "D:/Codes/DevOpsTool"` 指定共享项目根目录。`-Arch all -Release` 在输出目录的 `releases` 下保留独立归档，验收通过后同步到输出目录。程序版本由 `cmd/opstool/main_windows.go` 的 `appVersion` 统一提供，新增兼容功能递增次版本，修复递增补丁版本，重复编译不升版。

集成后的模块依赖要求 Go 1.26。构建脚本关闭 CGO，生成 `amd64` 和 `386` 两个独立的 EXE。构建 Win7 测试包时使用 `-Win7`，通过 `-GoExe` 指定与目标镜像补丁级别匹配的 [XTLS/go-win7 SDK](https://github.com/XTLS/go-win7#compatibility)。

```powershell
.\scripts\build.ps1 -Win7 -GoExe 'C:\SDK\go-win7\bin\go.exe'
```

Win7 测试包输出到 `dist/win7`。双击后打开原生 GDI 工作台。手测使用已更新的 Win7 SP1，DLL 加载需要 KB2533623 提供的功能。Win7 兼容性以目标镜像上的实测为准。 [微软 DLL 加载说明](https://learn.microsoft.com/en-us/windows/win32/api/libloaderapi/nf-libloaderapi-loadlibraryexw)

`-smoke` 使用隔离的测试夹具检查 SQL 高亮、标签切换和 3,000 次后台回调，并在自检结束后退出。GDI 模式还会检查工具栏和状态栏的可见性及尺寸。以下命令从源码运行，便于直接查看输出和退出码。

```powershell
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -smoke -render d2d
```

DLL 嵌入对应架构的 EXE，运行时校验并释放到 `%LOCALAPPDATA%\OpsTool\runtime`。编辑器 DLL 来自 SciTE 4.4.6 的 [64 位归档](https://www.scintilla.org/wscite446.zip)和 [32 位归档](https://www.scintilla.org/wscite32_446.zip)。随产物提供 `THIRD_PARTY_NOTICES.txt`。
