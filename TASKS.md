# 开发及验收记录

- [x] 读取项目要求，检查仓库和工具链。
- [x] 1 基础框架
- [x] 2 电源与保活
- [x] 3 启动器
- [x] 4 文件索引
- 用户指定暂缓 5 工作台和桌面面板
- 用户指定暂缓 6 密码管理（含接口）
- [x] 7 集成验收与交付
- [x] 8 截图标注、贴图、区域录屏、托盘和快捷键集成及便携包验证
- [x] 9 Windows 发布流水线、按标签发布及包一致性检查

1. 配置损坏恢复、数据库重开、同步事件测试通过。构建 amd64 成功。Windows --smoke=6s 实际创建托盘及 WebView2，前端调用 Ready，退出码 0。

2. 计划优先级、跨日、休眠跳时、补偿、幂等、提醒修改、授权和保活释放/恢复测试通过。生产构建通过。模拟执行器未发出关机或输入。

3. Win32 独立窗口、焦点、切换、方向键、Esc、模拟 Enter、冲突、搜索排序和生产构建通过。当前用户注册表及 AppsFolder 合并 422 条含 60 条仅登记。Alt+Space 实机冲突已提示。

4. 通过原生目录增删改名、排除项、暂停恢复及重建、Everything 响应解析与超时回退测试。5 万条基准约 10.35 ms。未检测到实际 Everything 进程，实机互操作待验。

7. 完成按需面板与清单进程、备份恢复、登录启动设置和发布脚本。Go 测试/竞态检测、七页 WebView2、Win32 电源申请释放、重复启动、IPC 模拟回包通过。工作集及未验项目见 docs/TEST_REPORT.md。git archive 干净源码执行 build.ps1 通过。发现无 .git 时 Tailwind 额外扫描依赖，已限定到 src 下的 TSX。

8. 1.1.0 新增截图与录屏。原生合成窗口测试覆盖反向框选、七种标注、撤销重做、贴图缩放、PNG 保存重试、录制暂停和快捷键停止。隔离剪贴板回读、H.264 解码、录制中断、旧配置升级和八页 WebView2 回归通过。Ctrl + Alt + R 在本机冲突，录屏默认改用 Ctrl + Alt + F9。1080p 合成画面实测与未覆盖场景见 docs/TEST_REPORT.md。

9. 用独立源码副本完成 Windows 构建、单元测试、模块校验和 go vet。发布检查通过 AMD64、版本、提交、文件清单和 SHA-256 验证，错误标签及提交号均被拒绝。远端结果见 [Actions 运行记录](https://github.com/AdRainty/DesktopHub/actions/workflows/release.yml) 和 [发布附件](https://github.com/AdRainty/DesktopHub/releases)。
