# 本地打包与复用验收

本目录为未发布的独立 Go 模块。打包仅在本地生成源码候选及 SHA256 校验文件。脚本不创建标签、不上传远程、不更改应用版本。源码包不包含 Go SDK 和外部模块缓存。

## 修改接口后

在 Windows 模块目录下用 Go 1.26.0 或更新版本执行。先查看导出变更，确认兼容性，更新 API 指南、示例与变更记录，再生成快照并评审差异。

~~~powershell
$env:CGO_ENABLED = '0'
$env:GOWORK = 'off'
go test -count=1 -run '^TestPublicReference$' ./uitest -args -write-public-reference
git diff -- docs/REFERENCE.md
.\scripts\test-winui.ps1
.\scripts\test-winui.ps1 -Win7 -GoExe 'D:\SDK\go-win7\bin\go.exe'
~~~

脚本同时测试 amd64 和 386，检查实际依赖、vet、构建和必跑用例。外部消费测试在空目录另建模块，复制各示例的生产源码，通过 replace 引用本地框架，关闭代理并执行独立桌面自检。跨项目测试不依赖父项目。

## 兼容性和独立消费

保留上一版经评审的 REFERENCE.md，再从模块根目录运行以下命令。基线是显式文件，解压后的检查无需 Git 历史。

~~~powershell
.\scripts\check-winui-api.ps1 -Baseline ..\previous\docs\REFERENCE.md
~~~

检查按包、接收类型和名字对照声明，忽略注释、换行和文件移动。新增项会列出，删除、签名或类型变化、结构体字段变化返回失败。新增字段也可能影响无键字面量。声明对比不推断行为、隐式接口满足或全部 Go 兼容性。仍须运行外部消费测试。hello 校验深色 PNG，其余 monitor、controls、gallery、accessibility、textviewer、workspace 通过隔离桌面自检。模板也会在独立项目中运行。

## 生成本地候选

使用干净的 Git 检出，输出目录放到模块外。把示例 SDK 位置改为已安装的 XTLS/go-win7 路径。先备好两套工具链和 go.sum 对应的模块缓存。

~~~powershell
.\scripts\package-winui.ps1 -OutDir 'D:\Builds\WinUI' -Win7GoExe 'D:\SDK\go-win7\bin\go.exe'
~~~

脚本从 HEAD 中只归档当前模块。在输出目录下的独立 .check 子目录解压并离线运行两套门禁。全部成功后输出 zip、同名 .sha256、源提交号和验收目录。已存在的候选不会被覆盖。接收方核对 SHA256 后解压，在自己的项目中按 [接入说明](../README.md#接入其他项目) 使用本地 replace。解压副本可直接测试，无需 Git。重新从提交打包时需要 Git 检出。

## 实机复核

- 在真实 Win7 SP1 和现代 Windows 上分别验证启动、字体回退、原生子窗。双工具链构建与当前机器的执行不能代替旧系统实测。
- 在不同 DPI 的实体显示器间拖动两个窗口及所属弹窗，检查缩放、输入法候选位置、选择和关闭后焦点。
- 使用交互会话验证系统文件选窗的取消、覆盖确认、Unicode 路径和 RDP 剪贴板延迟。不要在普通测试中访问系统剪贴板。
- 如需对外分发，先由项目所有者确认许可、模块地址、签名与版本。当前仓库没有为独立框架指定公开分发许可。
