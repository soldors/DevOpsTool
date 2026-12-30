# 用 WinUI 创建独立桌面工具

在 Windows 上准备 Go 1.26.0 或更新的兼容工具链和 PowerShell。Win7 SP1 目标请另备 XTLS/go-win7 补丁 SDK。源码和脚本面向 Windows amd64、386，关闭 CGO。独立框架的分发许可尚待项目所有者确认。

## 先校验源码和依赖

在可信的 WinUI 源码目录使用打包脚本核对收到的 zip 和可信交付记录中的摘要。确认匹配后再解压。SHA256 用于核对字节内容，不能验证发布者身份。

~~~powershell
.\scripts\package-winui.ps1 -Archive $zip -ExpectedSHA256 $expected
Expand-Archive -LiteralPath $zip -DestinationPath $destination
~~~

在解压得到的 winui 目录工作。源码包没有附带 Go 和模块缓存。先在联网的构建环境用模块自己的 go.mod 和 go.sum 执行 go mod download 和 go mod verify。离线机应备好同版本的 golang.org/x/sys 模块缓存及校验文件。可以用 go env GOMODCACHE 检查位置。下面的命令仅设置本次进程环境。

## 从模板开始

~~~powershell
$env:CGO_ENABLED='0'
$env:GOWORK='off'
$env:GOPROXY='off'
$env:GOTOOLCHAIN='local'
.\scripts\new-winui-project.ps1 -ProjectDir '..\我的 工具' -Module example.org/tools/demo -WinUI .
Push-Location -LiteralPath '..\我的 工具'
try {
    foreach ($arch in 'amd64','386') {
        $env:GOARCH=$arch
        go build -mod=readonly -o "tool-$arch.exe" .
        if ($LASTEXITCODE) { throw 'build failed' }
        & ".\tool-$arch.exe" -smoke
        if ($LASTEXITCODE) { throw 'smoke failed' }
    }
} finally { Pop-Location }
~~~

选择空目录或新目录。模板提供输入、回车提交、按钮和状态文本。直接启动生成的 exe 可进入交互窗口。自动测试只使用 -smoke。Win7 构建时将 -GoExe 指向补丁版 go.exe，构建也使用同一可执行文件，最后按[交付检查](RELEASE.md)实机复核。

## 换机器或升级

生成器只在新项目中写入本地 replace。移动目录后运行 go mod edit '-replace=github.com/soldors/winui=../winui' 并执行 go mod tidy。升级前保留旧版声明快照，比较接口并重跑项目测试。确认正式发布地址和版本后再移除本地 replace。不要提交指向个人机器的绝对路径。
