# Desktop Hub 架构

## 进程与生命周期

同一个 Windows amd64 EXE 有三个职责。

- 常驻进程取得会话内互斥锁并打开唯一的数据库连接池，拥有托盘、Win32 消息循环、热键、启动器、电源、调度、文件监听和搜索。第二个常规实例向已注册的隐藏窗口投递唤起消息后退出。模拟实例的名称和数据目录独立。
- 面板进程按需运行 Wails v2，嵌入 Vite 编译的 React、Tailwind 和 TypeScript 页面。关闭主窗即退出该子进程，释放 WebView2，其余功能由常驻进程继续提供。面板关窗后未保存表单会丢失。该设计用重新打开时的初始化延迟换取更低后台工作集。
- 清单进程只读扫描 Windows 应用来源。它在返回结构化结果后退出，释放 Shell COM 组件。常驻进程对扫描设 45 秒超时。

`internal/panel` 使用继承的标准输入输出匿名管道，按行传输 JSON 和带序号的回复。无本机 HTTP 服务或外部端口。`internal/app/dispatch.go` 是面板可调用的明确方法列表。文件选择在面板内调用原生对话框，数据库和系统动作留在常驻进程。查询结果执行使用后端 ID，启动器只执行当前后端返回的项目。子进程收到 EOF 自动退出。

## 电源与调度

`internal/scheduler` 用本地日历计算候选，`plans` 的空字符串代表跳过。按本地日期和分钟生成去重键，执行自动计划之前先在 `attempts` 持久化认领。失败默认不重复尝试。15 秒内定时复核，接近触发点时缩短等待，计划调整、唤醒和时钟消息可提前唤醒。正常连续检查容差 30 秒。

`internal/eventbus` 在复制订阅列表引用后释放锁，按注册顺序同步通知。关机开始事件令 `internal/keepalive` 暂停并释放系统请求。记录状态及 SQLite 检查点后才调用执行器。失败事件、系统取消事件或模拟完成事件触发保活恢复。90 秒后进程仍在运行会报告疑似取消。Windows 关机命令保持固定参数，不接收用户拼接的命令行。真实关机授权不参与常规导出。

## 搜索与索引

`internal/search.Catalog` 在替换清单时计算中文拼音和首字母，按文本、置顶、频次、时间和类型评分。空输入取置顶、最近项，首用提供内置命令。`SearchProvider` 允许文件查询独立实现。Windows 注册表只读枚举 HKCU/HKLM 各视图的 App Paths 和 Uninstall。应用候选按目标合并，补充开始菜单及桌面引用与 Shell AppsFolder 中的包应用。不会执行 UninstallString。

`internal/search/provider` 选择 Everything 或本地实现。按 voidtools [SDK](https://www.voidtools.com/support/everything/sdk/) 的 IPC Query2W 定义发送有界请求，按关联标识校验响应、字节偏移和 UTF-16 长度。发生异常则降级到 SQLite，冷却后重试。未附带 DLL，不安装 Everything。Windows 目录通知与 IPC 封装在 `internal/platform/windows`。

`internal/search/nativeindex` 在每个根目录使用一个递归异步 ReadDirectoryChangesW 句柄，按 220 毫秒窗口聚合，文件夹新增递归补扫，删除按路径边界移除。溢出和定期六小时校验会重新扫描；按批次限速、增量写入、使用临时已见集合删除失效记录。取消时发信号，取消并排空重叠 I/O 后再关句柄。目录项只记录路径、文件名、扩展名、大小、时间和派生拼音。

## 边界与持久化

- `internal/platform/windows` 锁定原生窗口消息线程。窗口类和钩子在原生线程管理。托盘处理 Explorer 重启广播。应用不注入 Explorer。
- `internal/config` 校验配置，同目录写入临时文件、同步和替换；配置异常只以暂停状态恢复。
- `internal/storage` 按文件名顺序应用内嵌 SQL 迁移，事务维护 user_version。WAL、忙等待和单数据库连接用于控制写入竞争。明确的 JSON 备份只含用户可迁移数据，恢复在单个事务内完成。
- 默认完全本地。界面资源均在 EXE 内。除用户主动打开的目标外，无应用自建的外部请求。Windows 和 WebView2 自身的系统行为受宿主设置管理。
- 本版暂缓 3.5 与 3.6，未引入桌面操作或密码处理代码。
