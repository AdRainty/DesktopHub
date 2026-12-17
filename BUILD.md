# Windows 构建

## 环境

- Windows x64、Go 1.26.0 或兼容工具链、Node.js 22.19 和 npm 10。
- MinGW-w64 的 `windres.exe` 需可从 PATH 调用。若已安装 Windows SDK，脚本优先使用 x64 rc.exe 编译 RC，再由 windres 转为 COFF。无 SDK 时由 windres 直接处理。图标已入库，修改图标可先执行 `go run ./build/icon`。
- Wails v2 通过 Go Modules 使用，无需全局 Wails CLI。SQLite 使用 modernc.org/sqlite，无运行时数据库依赖。完整设置面板需要系统 WebView2 Runtime。
- 第一次构建需要从 Go 模块源和 npm 下载锁文件对应的项目依赖。已装依赖后可用 `-SkipInstall`。目标机器运行不需要上述编译工具。

## 一键构建

在仓库根目录执行。

```powershell
.\build.ps1
```

脚本显式指定 Windows amd64 和 CGO_ENABLED=0。依次执行 npm ci、tsc、Vite、资源编译、Go 测试、生产链接、许可收集和白名单打包。开发时可执行 `.\build.ps1 -SkipInstall -NoPackage`。构建使用 `desktop,production,wv2runtime.error`，缺少 WebView2 时不触发安装。未包含代码签名。输出如下。

- `out/DesktopHub.exe` 标准模式单文件。
- `out/DesktopHub-1.3.1-windows-amd64-portable.zip` 便携包，含便携标记、文档、配置样本与插件示例。
- `out/weekday.dhplugin` 本地导入示例，便携包的 `examples` 目录中包含同一份文件。
- `out/THIRD_PARTY_NOTICES.txt` 与 `out/SHA256SUMS.txt`。

构建前端前没有 `frontend/dist`，此时直接在根执行 `go build` 会缺少嵌入资源。请先运行构建脚本。本机 Go 工具链为 386，独立执行命令也需设置 GOARCH。

## GitHub Actions 构建与发布

[Windows release](https://github.com/AdRainty/DesktopHub/actions/workflows/release.yml) 在推送到 `main`、向 `main` 提交 PR 或手动选择分支运行时只构建和测试。Windows 任务使用只读权限，调用同一份 `build.ps1`，执行模块校验、Go 静态检查及 `tests/package.ps1`。通过后保留 14 天构建产物。

正式发布使用 `v主版本.次版本.修订号` 标签。保持 `build/windows/app.rc` 的数字及字符串版本与 `app.manifest` 一致，ZIP 名称从 EXE 版本生成。以下命令适用于本地 `master`、GitLab `origin/master` 和 GitHub `github/main` 的双远端布局。每个正式版本使用新标签。

```powershell
git push origin HEAD:master
git push github HEAD:main
# 确认 main 构建通过，且 HEAD 仍是该提交
.\build.ps1
$tag = 'v' + (Get-Item .\out\DesktopHub.exe).VersionInfo.ProductVersion
.\tests\package.ps1 -Tag $tag -Revision (git rev-parse HEAD)
git tag -a $tag -m '填写本次版本的更新说明'
git push github "refs/tags/$tag"
```

标签触发全新构建。标签、EXE 版本、源码提交、AMD64 架构、压缩包清单、内外文件及 SHA-256 通过检查后，独立发布任务才获得写权限。发布任务只接收已验证的构建产物，通过 GitHub API 核对远端标签和读取标签注释，将 EXE、便携 ZIP、第三方许可与校验清单上传至 GitHub Release，随后下载复验。

若需要用修订后的流水线补发已有标签，在 Actions 选择 Windows release → Run workflow，分支选择 `main`，在 `tag` 填写现有的 `vX.Y.Z` 标签。流水线本身来自 main，构建源码严格取自指定标签。表单留空时按所选分支构建。已公开版本仅复核，不覆盖附件。

## 验收命令

```powershell
$env:GOARCH="amd64"
$env:CGO_ENABLED="0"
go mod verify
go test -count=1 ./...
go vet ./...
.\tests\package.ps1
go test -run '^$' -bench BenchmarkSearch50K -benchtime=15x ./internal/search/nativeindex
.\tests\webview.ps1
go test -tags pluginintegration -run TestWidget -count=1 -v ./internal/plugins
.\tests\performance.ps1 -ClosePanel
```

WebView2 脚本会创建临时模拟目录并短暂显示界面，保存九页及深色、窄窗预览。只在 `e2e` 编译标签中启用内嵌页面验收，并将插件文件选择器替换为示例路径。

插件集成测试需要先构建 `out/DesktopHub.exe`。测试在临时目录创建独立数据库和 WebView2 配置，实际启动插件小窗，检查七个页面的交互、脚本隔离、状态恢复和位置。测试时请保持交互桌面可见。性能脚本使用生产 EXE，测量主进程及其窗口和 WebView2 后代进程，再次启动同一模拟实例验证唤回。请在无其他模拟实例的交互桌面顺序运行。

### 快速访问图标验收

默认测试使用内存响应、合成位图和本机项目图标，无需访问网站。交互式 Windows 可设置 `HUB_ICON_TEST` 指向独立的可写测试目录，设置 `HUB_TEST_APP_ID` 为已安装商店应用的 AUMID，再运行以下命令。测试会在该目录写入示例文件与测试窗口截图。可选的 `HUB_PUBLIC_ICON` 用于显式指定 chatgpt.com 的公开图片地址，以测试图片下载、缓存和离线读取。

```powershell
go test -count=1 -run '^(TestShellIcons|TestLauncherIconWindow)$' ./internal/platform/windows
```

### 截图与录屏验收

在有 Media Foundation 和 H.264 编码器的交互式 Windows 上运行 `.\tests\capture.ps1`，可加 `-Race`。测试只使用合成图和自建窗口，输出放在 `out\capture-<随机编号>`。如果 PATH 中已有 ffprobe，脚本还会解码检查视频轨道、帧数和时长。ffprobe 仅供测试，运行应用不需要它。

真实剪贴板读写测试可加 `-Clipboard` 或在独立测试环境运行以下命令。测试子进程必须能创建全新的[非交互窗口站](https://learn.microsoft.com/en-us/windows/win32/winstation/window-stations)，否则测试会在写入前退出，避免影响现有剪贴板。

```powershell
$env:GOARCH="amd64"
$env:HUB_CLIPBOARD_TEST="1"
go test -count=1 -run '^TestCaptureClipboard$' ./internal/platform/windows
Remove-Item Env:HUB_CLIPBOARD_TEST
$env:HUB_VIDEO_BENCH="$PWD\out"
go test -count=1 -v -run '^TestFullHDRecording$' ./internal/platform/windows
Remove-Item Env:HUB_VIDEO_BENCH
go test -run '^$' -bench BenchmarkNV12FullHD -benchtime=20x ./internal/capture
```

原生交互测试需要显式选择。`TestPowerTimer` 使用固定空闲样本和真实计时器，在约 17 秒内验证连续两条模拟记录。原生测试申请后立即释放电源请求，读取当前会话、模拟输入限制、应用清单和最近的 1074 事件摘要，使用独立测试窗口与模拟命令。不会调用关机、写入登录启动项或发送输入。

```powershell
$env:HUB_GUI_TEST="$PWD\out"
$env:HUB_CHECK_POWER="1"
go test -count=1 -timeout 30s -v -run '^TestPowerTimer$' ./internal/app
$env:HUB_CHECK_INVENTORY="1"
go test -count=1 -timeout 25s -v ./internal/platform/windows
Remove-Item Env:HUB_GUI_TEST,Env:HUB_CHECK_POWER,Env:HUB_CHECK_INVENTORY
```

竞态检测另需现有 64 位 C 编译器。仅生产构建关闭 CGO。

```powershell
$env:CGO_ENABLED="1"
$env:CC="x86_64-w64-mingw32-gcc"
go test -race ./...
```

不得用真实关机代替模拟测试。

### 连接型插件宿主

在 Windows 上运行 `go test ./internal/connection ./internal/plugins ./internal/platform/windows` 可验证路由、授权、配置沿用与插件管理。需要单独检查网页登录时，可在交互桌面运行 `go test -tags e2e -run "^TestServiceBrowser$" ./internal/platform/windows`。该测试使用临时浏览器目录和本机模拟服务。
