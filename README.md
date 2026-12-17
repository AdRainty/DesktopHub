# Desktop Hub

[下载 Windows x64 版](https://github.com/AdRainty/DesktopHub/releases/latest) · [GitHub Actions](https://github.com/AdRainty/DesktopHub/actions/workflows/release.yml)

Windows 10/11 x64 云电脑上的个人效率工具。一个 EXE 提供托盘、定时关机、会话保活、全局快速访问、文件搜索、网址收藏、离线插件市场、截图标注、贴图和区域录屏。中文界面支持浅色、深色和跟随系统。日常使用无需安装 Go、Node、数据库或第三方搜索软件。

## 开始使用

首次使用建议下载发布页中以 `-windows-amd64-portable.zip` 结尾的便携包。单独下载 `DesktopHub.exe` 可使用标准模式。可用 PowerShell 的 `Get-FileHash` 对照同一版本的 `SHA256SUMS.txt` 校验下载文件。

1. 解压便携包到有写入权限的本机目录，保留 `portable.flag`，运行 `DesktopHub.exe`。独立 EXE 不带标记时使用 `%APPDATA%\DesktopHub`。主面板需系统已有 WebView2。
2. 试按 **Alt + Space**，或右击托盘图标选择「快速访问」。若热键冲突，进入「快捷启动」改用 Ctrl + Alt + Space 或其他组合。
3. 在「定时关机」核对本地时间和星期规则。**默认每天 20:00 的计划已启用，首次实际自动关机前必须单独授权。** 保活、补偿执行、登录启动默认关闭。首次体验可在命令行运行 `.\DesktopHub.exe --dry-run`，使用独立配置与模拟执行器。
4. 关闭主面板会释放面板的 WebView2。托盘、快捷键、调度和已启用的插件继续工作。右击托盘选择「退出」才会停止全部任务。

## 插件市场

主面板、托盘和快速访问都能打开「插件市场」。从内置目录选择桌面时钟、专注计时、随手便签、时光进度、色值转换或字数统计。先点「安装」，再点「启用」显示独立小窗。拖动标题栏移动，拖动四边或四角调整大小，用滑块调节背景透明度。每个小窗单独记住这些设置。

在「本地导入」选择可信的 `.dhplugin`、`.zip` 或插件目录。便携包内附 `examples/weekday.dhplugin`，可用它试装「星期卡片」。插件不依赖在线目录，启用后需要 WebView2，详情见[插件使用与开发指南](docs/PLUGINS.md)。

## 截图与录屏

- **Ctrl + Alt + S** 拖动框选，在工具栏添加图形、箭头、画笔、荧光笔、马赛克或文字。按 Enter 复制，Ctrl + S 保存 PNG，Ctrl + T 将截图贴到屏幕。
- **Ctrl + Alt + F9** 框选录屏范围，确认后开始。再次按此键停止，保存本地无声 MP4。也可使用控制条或右击托盘暂停、继续和停止。
- 快捷键冲突时从托盘或「截图与录屏」启动。可自定义快捷键、保存路径、鼠标指针与帧率。便携模式默认保存到 `data\Captures`。录屏使用系统 Media Foundation 和 H.264 编码器，不需要另装 FFmpeg。

## 快速访问命令

在最近使用、搜索结果或主面板的快捷项上点右键。普通文件支持 Windows「打开方式」，文件和文件夹可以选择本机程序，检测到 VS Code 时可直接用它打开。对本机 EXE 和应用快捷方式可选择「以管理员身份运行」。在快速访问中也能用 **Shift + F10** 打开选中项的菜单。

快速访问和控制面板共用图标。Windows 应用、文件夹及文件按实际项目读取资源管理器图标。已收藏的网址默认按需读取站点的 `/favicon.ico`，失败显示地球。可为快捷项选本地图标，网址还支持指定图片链接。在「快捷启动」关闭「联网获取已收藏网址的图标」后只用本地数据与缓存。

| 输入 | 行为 |
|---|---|
| 软件名、拼音或首字母 | 混合匹配应用、命令、文件和收藏 |
| `file 合同 ext:pdf` | 限定文件名、路径和扩展名 |
| `bookmark 文档` | 搜索自定义网址 |
| `shutdown` 或 `shutdown 21:30` | 打开计划页，或确认后修改今天的计划 |
| `keepalive` / `settings` | 管理保活或通用设置 |
| `snip` / `record` | 框选截图或选择录屏区域 |
| `plugins` / `widget` | 浏览、导入或管理本机插件 |

注册表扫描只读。没有可靠启动入口的记录标为「仅登记」，不会执行卸载命令。文件索引和使用记录留在本机。请勿将口令或令牌放在快捷项参数、网址或备注等普通文本字段。

## 开发与交付

在 Windows PowerShell 或 PowerShell 7 中运行 `.\build.ps1`。输出位于 `out`，包括单 EXE、便携 ZIP、第三方许可和 SHA-256 清单。发布包不含用户数据。

- [用户手册](docs/USER_GUIDE.md) · [限制与排障](docs/KNOWN_ISSUES.md)
- [构建与测试](BUILD.md) · [架构](ARCHITECTURE.md) · [测试报告](docs/TEST_REPORT.md)
- [默认配置样本](config/default.json)

本版按用户调整后的范围交付。桌面工作台、分区面板及密码管理暂缓。
