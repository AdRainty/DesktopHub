# Desktop Hub 架构

## 进程与生命周期

启动时先读取设置、准备内置命令、注册托盘和快速访问热键。前台启动随后创建主面板进程，登录启动保留托盘模式。此时面板状态查询和快速访问都可用。存储、插件恢复、截图服务和登录启动检查互不等待。主库打开并校验计划与授权后，再启动电源管理、文件索引、快捷项和应用清单。搜索目录在写锁内替换，刷新已打开的快速访问窗口时保留正在进行的输入法组合和已排队的回车操作。

面板按功能读取 `loading` 标志。尚未就绪的操作立即返回提示，后台完成后通知面板刷新。配置锁与电源锁分离，需同时持有时先取配置锁。退出时先取消任务，等初始化工作结束后再关闭各模块和数据库。`internal/startup` 将模块名称和耗时直接写到日志，不依赖 SQLite。

同一个 Windows amd64 EXE 有四种运行方式。

- 常驻进程取得会话内互斥锁并管理应用与插件数据库，拥有托盘、Win32 消息循环、热键、启动器、电源、调度、文件监听和搜索。第二个常规实例向已注册的隐藏窗口投递唤起消息后退出。模拟实例的名称和数据目录独立。
- 面板进程按需运行 Wails v2，嵌入 Vite 编译的 React、Tailwind 和 TypeScript 页面。关闭主窗即退出该子进程，释放 WebView2，其余功能由常驻进程继续提供。面板关窗后未保存表单会丢失。该设计用重新打开时的初始化延迟换取更低后台工作集。
- 清单进程只读扫描 Windows 应用来源。它在返回结构化结果后退出，释放 Shell COM 组件。常驻进程对扫描设 45 秒超时。
- 插件进程仅在启用后创建。每个插件有一个工具窗口和 WebView2 控件，使用与面板分开的插件专用 WebView2 数据目录。关闭面板不终止插件。

`internal/panel` 使用继承的标准输入输出匿名管道，按行传输 JSON 和带序号的回复。无本机 HTTP 服务或外部端口。`internal/app/dispatch.go` 是面板可调用的明确方法列表。文件选择在面板内调用原生对话框，数据库和系统动作留在常驻进程。查询结果执行使用后端 ID，启动器只执行当前后端返回的项目。子进程收到 EOF 自动退出。

## 本地插件市场

- `internal/plugins` 使用 `go:embed` 装载内置目录。外部内容只能通过面板原生选择器手动导入。常驻进程在本机路径校验后限量读取清单与自包含页面，ZIP 在内存中读取，目录通过 `os.OpenRoot` 限定文件范围。清单按规定字段和类型解析，禁止覆盖 `hub.` 命名空间。预览只返回元数据，将确认绑定到内存快照。内容标识为规范化清单 JSON、单个零字节和页面 UTF-8 内容的 SHA-256。
- 独立的 `plugins.db` 由 `internal/plugins/schema.sql` 初始化。安装、更新和删除分别由单条 SQLite 语句完成，按 ID 保存代码副本、版本、来源、启用状态、位置和私有 JSON。启用前重算内容标识。数据库打开失败时记录错误，保留托盘与其他模块。常规设置和用户数据备份均不导出脚本。
- 每个插件通过固定参数 `--plugin-host` 启动本程序。常驻进程持有会话、超时和取消句柄，使用匿名管道传递启动数据和窗口命令。回传只接受就绪、脚本错误、位置和状态，目标 ID 由会话确定。停用和退出时关闭输入管道并等待最后的数据写入，超时取消。正常退出程序保留启用状态，单独关闭窗口或异常退出则停用。新窗口避让其他已启用插件的保存位置，重启恢复时使用工作区坐标约束。
- `internal/platform/windows/plugin_host.go` 使用 go-webview2 直接承载本机页面，独立于面板的 Wails API。工具窗不置顶，不注入 Explorer。插件脚本在仅允许脚本运行的沙箱 iframe 中执行，采用独立的不透明来源。外层检查消息来源、类型与数据大小，禁用宿主对象，拒绝权限请求，用内容安全策略和资源拦截限制网络访问。离线插件通过 `hub.save` 提交自己的状态，宿主合并 200 毫秒内的连续写入。依然需要信任插件来源，校验值不能代替作者认证。设计参考 [WebView2 安全建议](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/security)和 [iframe 沙箱说明](https://developer.mozilla.org/en-US/docs/Web/HTML/Reference/Elements/iframe)。

- `hub.saveAndWait` 为需要持久化结果的页面返回写入回执。插件管理器按所属会话回传请求编号和成功与否，WebView2 只在窗口线程接收确认。模态文件框关闭时延后核对窗口是否可用和拥有焦点。窗口尺寸在系统拖拽结束时换算为逻辑像素，随布局保存。旧记录缺少宽高时使用清单尺寸。

### 连接型插件与主题

`apiVersion: 2` 的本地 HTML 包在清单中声明有限个 HTTPS 路由。插件市场预览请求方法、路径及通道。`internal/connection` 校验服务地址、路由模板及参数，限定 JSON 大小，拒绝任意请求头和重定向。升级时跳过已移出目录的内置包，保留原文件供旧版使用。

插件使用 `hub.connect` 串行调用。宿主页面持有一次启动有效的授权标记，授权框在沙箱外显示目标站点，接受真实点击并单独传递令牌。连接设置和用户选择记住的令牌经当前用户 DPAPI 加密后原子写入。包内容摘要改变时，旧配置留在加密文件中。宿主先展示站点和授权提示，插件尚无服务访问权限。用户点击「沿用配置」后，宿主只使用原站点及身份，将设置及原会话绑定至新版摘要。选「重新设置」不复用授权，新的设置成功保存后才替换旧配置。更改站点、API 根路径、登录路径或账户会分配新的会话并取消旧令牌复用。连接型插件没有 `hub.save` 或 `hub.saveAndWait`，请求正文和结果只在内存中传递，宿主不将它们写入插件状态。

网页通道使用专用 WebView2 用户目录。交互登录时禁用 Web 消息和宿主对象，允许 HTTPS 同窗跳转，在原生标题栏显示实际站点。每笔网页请求使用一次性同源文档，浏览器自行发送同源凭据。宿主核验来源与当前文档，插件只能获得响应状态和 JSON 内容。OpenAPI 通道使用独立的 Go HTTP 客户端，不共享浏览器 Cookie。取消插件时中止等待并释放窗口。设计参考 [WebView2 用户数据目录](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/user-data-folder)。

启动时将应用主题随窗口参数传给子进程。通用设置变更时，现有管道发送新的主题值。HTML 宿主在跟随系统时监听 `prefers-color-scheme`，将最终的 `light` 或 `dark` 写入页面根元素的 `data-theme`。切换主题不重载页面。

## 截图、贴图与录屏

- `internal/app/capture.go` 统一处理托盘、快速访问和设置页入口。各功能有独立的 RegisterHotKey 标识，配置变更时检查冲突。旧设置在解码前补入 Capture 默认值，用户清空的键和关闭的指针选项仍然保留。
- `internal/capture` 维护选区、八个缩放点、标注历史、工具栏停靠与 NV12 转换。`internal/platform/windows/capture_*.go` 由现有 Shell 线程管理窗口，用不可变状态快照通知面板。按需分配顶向下 DIB。预览、剪贴板、PNG 与贴图共用图像合成，辅助线和工具条只绘制在预览阶段。文字输入使用 Win32 EDIT。贴图持有选区副本，关窗释放图形对象。
- 录屏只在确认后创建工作线程。先隐藏编辑器并等待桌面合成，按固定选区取帧，按需合成指针，在专用 MTA 线程使用 [Media Foundation Sink Writer](https://learn.microsoft.com/en-us/windows/win32/medfound/tutorial--using-the-sink-writer-to-encode-video) 和 [H.264 编码器](https://learn.microsoft.com/en-us/windows/win32/medfound/h-264-video-encoder)。媒体组件只在录屏时加载，不随包分发。暂停期间停止取帧，时间戳使用扣除暂停时间的实际单调时钟。
- 录制边框是镂空的独立窗口。控制条优先停靠在录区外，放不下时尝试 [WDA_EXCLUDEFROMCAPTURE](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setwindowdisplayaffinity)，不支持时只留托盘和快捷键。退出时先取消录制并等待收尾。输出使用同目录临时文件，编码成功后才以不覆盖已有文件的方式改名。图片不经面板管道或数据库。

## 电源与调度

`internal/scheduler` 用本地日历计算候选，`plans` 的空字符串代表跳过。按本地日期和分钟生成去重键，执行自动计划之前先在 `attempts` 持久化认领。失败默认不重复尝试。15 秒内定时复核，接近触发点时缩短等待，计划调整、唤醒和时钟消息可提前唤醒。正常连续检查容差 30 秒。

`internal/eventbus` 在复制订阅列表引用后释放锁，按注册顺序同步通知。关机开始事件令 `internal/keepalive` 暂停并释放系统请求。记录状态及 SQLite 检查点后才调用执行器。失败事件、系统取消事件或模拟完成事件触发保活恢复。90 秒后进程仍在运行会报告疑似取消。Windows 关机命令保持固定参数，不接收用户拼接的命令行。真实关机授权不参与常规导出。

### 会话判定与输入

`internal/keepalive.Controller` 通过会话通知和 `WTSInfoEx` 复核活动、解锁状态。明确锁屏或断开后，先等收到连接、解锁等正向通知，再验证当前会话。会话暂停、系统挂起、结束会话、计划关机分别跟踪。调度器在常规 15 秒复核和下次输入到期时间之间取较早值，避免将自定义间隔向上取整。持续空闲和两次尝试之间的时间都必须达到间隔。

`Power.Interval` 保留原鼠标间隔，`Power.ScrollInterval` 独立保存键盘间隔，旧配置缺省为 240 秒。自动和系统模式只请求电源。发送前复核会话、Windows 限制、组合键和鼠标按钮、最近输入时间。`SendInput` 只允许零位移或固定的 `VK_SCROLL` 按下与释放序列。部分发送时仅补未配对的抬键，避免重复切换。模拟运行不调用发送接口。

### 保活诊断

保活状态按变化记录，输入尝试逐次写入活动表和轮转日志。每 128 次输入清理一次旧的「保活输入」样本，清理时保留最近 4096 条，不清理配置、会话变化和其他活动。「保活日志」先筛选再取最近 100 条。面板按保活记录计数刷新，导出使用单独的字段列表。

「关机来源」仅在打开对应页或手动刷新时查询。`internal/platform/windows` 在同一系统线程调用 `EvtQuery`、`EvtNext` 和 `EvtRender`，按时间倒序读取系统日志。最多检查 20 条 1074 事件，返回至多 5 条 User32 记录。仅传出本地时间、进程文件名、规范化类型和原因码，不持久化系统事件。

## 搜索与索引

`internal/search.Catalog` 在替换清单时计算中文拼音和首字母，按文本、置顶、频次、时间和类型评分。空输入取置顶、最近项，首用提供内置命令。`SearchProvider` 允许文件查询独立实现。Windows 注册表只读枚举 HKCU/HKLM 各视图的 App Paths 和 Uninstall。应用候选按目标合并，补充开始菜单及桌面引用与 Shell AppsFolder 中的包应用。不会执行 UninstallString。

`internal/search/provider` 选择 Everything 或本地实现。按 voidtools [SDK](https://www.voidtools.com/support/everything/sdk/) 的 IPC Query2W 定义发送有界请求，按关联标识校验响应、字节偏移和 UTF-16 长度。发生异常则降级到 SQLite，冷却后重试。未附带 DLL，不安装 Everything。Windows 目录通知与 IPC 封装在 `internal/platform/windows`。

`internal/search/nativeindex` 在每个根目录使用一个递归异步 ReadDirectoryChangesW 句柄，按 220 毫秒窗口聚合，文件夹新增递归补扫，删除按路径边界移除。溢出和定期六小时校验会重新扫描；按批次限速、增量写入、使用临时已见集合删除失效记录。取消时发信号，取消并排空重叠 I/O 后再关句柄。目录项只记录路径、文件名、扩展名、大小、时间和派生拼音。

## 快捷项右键操作

`internal/platform/windows/shortcut_menu.go` 为原生启动器和 WebView2 面板生成同一份操作列表。启动器通过 Win32 弹出菜单处理鼠标和键盘，面板在自己的窗口中处理定位和焦点。面板只提交目录项 ID 和操作 ID，常驻进程重新查询目录并校验允许的操作。外部程序由原生选择器指定，目标路径按单个参数编码。普通文件使用 [SHOpenWithDialog](https://learn.microsoft.com/en-us/windows/win32/api/shlobj_core/nf-shlobj_core-shopenwithdialog) 提供系统打开方式。管理员运行需明确确认，只向 Windows 传入固定的 `runas` 操作。

## 应用、文件与网站图标

`internal/platform/windows/icons.go` 为启动器和设置面板提供共享缓存，最多 192 项，按最近使用情况淘汰，关闭时释放 HICON。后台队列分别处理 Shell 和网站请求。Windows 应用列表地址先用 [SHParseDisplayName](https://learn.microsoft.com/en-us/windows/win32/api/shlobj_core/nf-shlobj_core-shparsedisplayname) 获取 PIDL，再用 [SHGetFileInfoW](https://learn.microsoft.com/en-us/windows/win32/api/shellapi/nf-shellapi-shgetfileinfow) 取图标。文件和目录使用实际本机路径。主窗口仅提交已有的快捷项 ID，接收重新编码的透明 PNG，外部图片不会直接加载进 WebView2。

`internal/favicon` 对已保存网址使用根路径 `/favicon.ico` 或用户指定的图标链接。只接受公开 HTTP(S) 默认端口，限制目标地址及重定向，不带 Cookies，五秒超时。解码前限制体积和尺寸，缓存文件名为请求地址的 SHA-256，内容为最长边 64 像素的重新编码 PNG。七天后按需刷新，离线仍使用旧图。

## 边界与持久化

- `internal/platform/windows` 锁定原生窗口消息线程。窗口类和钩子在原生线程管理。托盘处理 Explorer 重启广播。应用不注入 Explorer。
- `internal/config` 校验配置，同目录写入临时文件、同步和替换；配置异常只以暂停状态恢复。
- `internal/storage` 按文件名顺序应用内嵌 SQL 迁移，事务维护 user_version。主库开启 WAL，最多两个连接，空闲保留一个。每个连接独立启用忙等待、外键约束并关闭 trusted_schema。完整扫描独占一个连接以保持临时表可见，只在写入批次时开启事务。明确的 JSON 备份只含用户可迁移数据，恢复在单个事务内完成。
- 界面资源均在 EXE 内。仅对用户保存的网址按需获取图标，可关闭外部图标请求。没有遥测、索引上传或第三方图标代理。Windows 和 WebView2 自身的系统行为受宿主设置管理。
- 本版暂缓 3.5 与 3.6，未引入桌面操作或密码处理代码。
