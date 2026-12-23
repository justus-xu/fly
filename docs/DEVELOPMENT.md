# 开发与检查

在 Mac 上直接使用 fly，请[下载通用安装包](INSTALL.md)。开发者可先看[从源码构建和安装](BUILD_FROM_SOURCE.md)，其中包括 Git、Make 和 Go 的安装、PATH 配置、离线转入、升级与卸载。

## 架构和端口

```text
web/src（Next.js / React / shadcn/ui）
       ↓ npm run build：静态导出
internal/server/ui（提交进 Git）
       ↓ go:embed
fly：7889 管理页与 API；7888 HTTP / SOCKS5 代理
```

运行程序只有一个 Go 进程，不运行 Next Node 服务，不新增控制端口。前端使用相对 `/api/*` 地址。管理 API 保持同源限制和仅本机监听。新增路由、异步检查和订阅事务接口见下方说明。

- `web/src/app/`：入口、布局、全局样式。
- `web/src/components/`：节点、订阅、帮助和页面组件。
- `web/src/components/ui/`：shadcn/ui 生成并纳入仓库的组件。
- `web/src/lib/`：API 类型、请求和状态刷新。
- `web/tests/`：交互、订阅链接脱敏和后台刷新竞争回归。
- `web/scripts/export.mjs`：将 Next 导出复制到嵌入目录；只清理生成目录。
- `internal/server/`：嵌入文件服务和管理 API。

## 环境

- Go 1.26.2 或更高（以 `go.mod` 为准）。
- Node.js 24 与 npm，前端依赖以 `web/package-lock.json` 为准。
- 项目当前锁定 Next.js 16.4.3、React 19.3.1；Tailwind CSS 4、shadcn/ui 与 Radix 组件。
- 字体采用系统字体，构建不需要下载 Google Fonts。

## 修改并构建前端

在仓库根目录执行：

```sh
make frontend
```

它会进入 web，用 `npm ci` 按锁文件安装，再构建并更新 `internal/server/ui/`。生成文件要和源码一起提交；不要手工编辑生成 JS/CSS。构建使用源码摘要作为 build ID，以减少无关生成变化。

如需把当前工作区的代码安装到开发机，在仓库根目录执行以下命令。

```sh
make install
fly restart
```

上面的命令直接嵌入 `internal/server/ui/` 中的静态文件。修改前端后要先运行 `make frontend`，否则安装的仍是旧页面。若开发机另有安装包版，用 `type -a fly` 核对命令指向，确保重启的是刚安装的版本。

[源码版升级](BUILD_FROM_SOURCE.md#升级源码版)使用 `fly upgrade` 跟踪当前分支的上游。此命令只安装已提交的代码，源码目录有未提交改动时会拒绝升级。开发中的修改请用 `make install` 验证。`fly version` 可查看 Go 构建时记录的版本和提交。安装包用户通过[重新安装新版](INSTALL.md#升级或重装)升级。

## 自动检查

```sh
cd web
npm ci --no-fund --no-audit
npm test
npm run build
npm run typecheck
cd ..
go test -race ./...
go vet ./...
go build -o fly .
git diff --check
```

或者使用 `make check` 做交互、类型、Go 测试和 vet；发布前仍需先 `make frontend`，检查生成资源是否与源码同步。GitHub Actions 不再随 push 或 Pull Request 自动运行；需要时可在 Actions → Check → Run workflow 手动触发。该工作流会重建前端，并逐一比较 `internal/server/ui/` 的文件清单和内容，再执行 Go 检查。React 在不同机器上可能把同一份页面数据拆成不同长度的内联脚本块；校验只合并相邻的 Flight 数据块后比较，其他 HTML 和所有 JS/CSS 等资源仍严格比对。实际嵌入文件保持 Next 原始输出。

另外三个构建回归用例验证 Flight 分块差异可被接受，而真实 HTML / 数据改动仍会被识别。

测试覆盖首次订阅、错误状态、节点搜索、地址复制、凭据遮挡、读取失败保护、StrictMode 请求取消，以及操作成功时遇到慢后台刷新。Go 资源测试会从实际 HTML 解析 JS/CSS 路径并验证响应，缺失资源必须返回 404，旧 `/panel/` 跳回唯一页面。

## 用演示数据预览，不读取个人订阅

先完成前端构建，然后在仓库根目录运行：

```sh
node web/scripts/preview.mjs 7899
```

打开 `http://127.0.0.1:7899`。它只使用脚本内的示例节点和订阅，不启动代理，不读取 `~/.fly/`。首次使用的空状态：

```sh
node web/scripts/preview.mjs 7900 --fresh
```

打开 `http://127.0.0.1:7900`。选择、保存和更新只影响演示内存。拍图完成后，在运行脚本的终端按 `Ctrl+C` 关闭；这些是临时测试端口，不属于 fly 的正常运行架构。

需要 Next 热更新的人可以在 web 中运行 `npm run dev`（通常使用 3000），但 API 没有另配开发代理，不能把它当作完整生产页面。完整交互请使用上面的演示服务，或构建后用 fly 的同源页面。不要把开发服务器当成第二套日常入口。

## 文档和截图

- 所有用户手册与图片保存在 `docs/`，使用仓库相对链接，能直接在 GitHub 阅读。
- fly 页面截图使用演示数据，避免公开真实节点、订阅凭据和流量信息。
- 插件教程固定为 ID `onnfghpihccifgojkpnnncpagjcdbjod`；升级插件后重新核对按钮和表单行为，不能混用同名产品截图。
- 截图来源、对应状态和未验证范围见 [images/README.md](images/README.md)。
- 任何测试输出、日志、截图和提交前都要检查订阅 URL；`~/.fly/` 不在仓库里。

[返回首页](../README.md) · [QA](QA.md)

内核并发检查补充：远端发现 v1.19.33 的日志等级和混合监听器关闭状态存在并发读写。仓库现保存同版本源码，通过本地 replace 应用已记录的并发补丁；安装不需额外工具。除既有日志 / 监听器补丁外，本轮为入站前缀、IP4P 标志、历史队列与 selector 增加受控并发回归，修复前均由 race 检测复现。源码来源和完整差异见 [third_party/README.md](../third_party/README.md)。

## 新电脑 / 新目录的真实程序验收

```sh
go build -o fly .
python3 scripts/acceptance/clean_room.py --binary ./fly --install
```

这个脚本只使用 Python 标准库。它在自己创建的临时目录安装程序，给真实 fly 子进程一个空 HOME、独立 FLY_HOME 和标准系统 PATH，去掉环境代理；节点、订阅、规则源和目标网站都由本地受控服务提供。它实际经过 mixed 端口验证 HTTP / SOCKS5，而不只调用内存函数。

覆盖：首次空状态、重复启动、有效订阅、带认证头的规则源、坏网页 / 坏内核规则回滚、CLI 更换失败、备用代理下载、新旧来源区分、拒绝 / 直连规则、无效编辑保护、订阅下载离线后的重启、导入文件离线重启、凭据文件权限、进程拥有的监听端口和停止。另外还有：谁在用 fly（经代理的在途请求归到发起它的进程、`fly connections` 与 `fly status` 的提示、全部断开真的掐断在途请求、守护进程和离线两种环境检查、离线时端口空闲与被占用）；多份订阅（添加即成为唯一当前订阅、两个方向切换、被拒绝的添加不保存、`fly update --all` 跳过本地导入、删除不干扰正在运行的那份）；采用订阅自带的 `dns` 和分组后 TCP 监听仍只有两个、没有 5353 的 UDP 监听；`fly upgrade --check` 指向非源码目录时拒绝且程序文件不变。程序归属只在 macOS 上断言，其它系统只验证接口的形状。可选的 lsof 清单只检查脚本自己启动的 PID；脚本退出时停止自己的实例并清理自己的目录。

它不读取个人 `~/.fly/`，不启动 Clash、不需要外部互联网目标，也不会修改浏览器代理。编译和安装依赖仍由开发环境 / CI 提供；这不是“未联网下载依赖”的证明。CI 在已完成构建后也执行这一验收。

## 运行时状态与 API

- 订阅先下载 / 展开节点来源 / 适配器校验，再准备规则资源和完整内核配置；启用有效候选、原子写来源缓存，最后保存地址。保存失败恢复旧运行配置和相应缓存。每个来源单独保存，旧来源不会被新来源顶替。
- 多份订阅保存在 `fly.yaml` 的 `profiles` 里，`current` 指向正在使用的一份；旧版单订阅字段在读取时自动迁移成一条。每份订阅的缓存按来源（在线地址，或本地导入的 `local-import/<id>`）单独保存，互不借用。添加、切换、改地址都是同一套事务：先下载并校验候选内容，启用通过后再写缓存，最后写 `fly.yaml`；任何一步失败都回到原来的运行配置和文件。只有“切换到已保存的订阅”允许退回该订阅自己的缓存，新地址必须当场验证通过。刷新不在使用中的订阅只替换它的缓存，不重载内核。
- 订阅是 Clash 配置时，`internal/sub/config.go` 采用它的 `proxy-groups`、`rules`、`sub-rules`、`rule-providers`、`dns`、`hosts`，其余顶层键记入 `info.ignored`。分组按订阅顺序保留，成员只能是保留的节点、内置策略或其它分组；名字与节点或 fly 自己的两组冲突时改名；互相成环的引用去掉闭环的那条；没有成员的分组删除，指向它的规则改到「🚀 Proxy」。第一个 `select` 分组把「🚀 Proxy」放在成员首位，规则目标不变；没有 `select` 分组时把指向 `MATCH` 目标分组的规则改到「🚀 Proxy」。「🚀 Proxy」的成员始终只有节点，否则订阅里“流媒体 → 节点选择”这类引用会和挂接成环。
- `dns` 只透传解析相关的键并强制去掉 `listen`，服务器地址校验协议，`#分组` 只能指向配置里有的代理；内核拒绝该块时 `StartCore` 不带 `dns` / `hosts` 重新启动，并在 `last_err` 与 `info.ignored` 里说明。`dns` / `hosts` 全程以 YAML 节点保存（`ExpandProviders` 也按节点编辑），`SplitResolution` / `SpliceResolution` 保证按 map 改写配置时 `nameserver-policy` 的先后不变。
- 自定义规则独立存 `rules.yaml`；归一化后放在订阅或内置规则之前。无效内容不写入。IP 网段规则可对实际解析出的目的 IP 匹配；域名检查接口只解释用户规则，不代替 DNS / 复杂订阅匹配。
- HTTP 规则资源跟随订阅更新，内核独立刷新间隔设为 0；下载直连 → 显式备用 → 已固定的当前节点。已有资源失败可保留同身份缓存并报告，初次必需资源失败拒绝候选。规则文件按请求身份（包含规范化认证头）与内容哈希保存不可变快照；来源缓存的 `info.rule_files` 绑定已接受路径，失败或中断不覆盖旧资源，用户规则重建也保留快照。旧版固定路径仅在加载已接受缓存时迁移，不用于新在线候选。
- `GET/POST/DELETE /api/checks` 管理一个有时限、可取消的异步任务；`generation` 防止旧来源结果用于新配置。手动延迟结果单独保留，网站测试不覆盖它。
- 手动延迟使用单次 HEAD、严格 HTTP 204、5 秒 / 节点、8 并发、90 秒 / 批次。网站使用固定公开地址的 GET 响应头、8 秒 / 站点，401/403/429 与连接错误分开。
- 自动健康每 300 秒执行，要求 Google 204，5 秒超时，使用内核的重复请求计时；不自动改变手动选择。
- 浏览器分流测试经过真实本机端口；当前节点网站测试直接固定实际适配器。自动选择只在该测试开始时解析一次，不通过偷偷切换 selector 来测试。
- 谁在用 fly：`internal/core/connections.go` 每 100 毫秒看一次内核自己的连接表（`statistic.DefaultManager`，只读）。新连接按源地址用内核的 `process.FindProcessName` 查一次程序路径（macOS 读 sysctl 套接字表和 `proc_pidpath`），每次采样最多 32 条，查不到最多再试两次。连接在两次采样之间结束时，从保留的 tracker 读最终计数补记流量；十分钟内没有流量的程序移出摘要。fly 不开 `find-process-mode`，不按进程拦截；`DELETE /api/connections` 是唯一会断开连接的入口。
- 环境检查：`internal/doctor` 只读。`system-proxy` 读 `scutil --proxy`，非 macOS 明确说不检查；`env-proxy` 检查守护进程启动时的环境（`app.New()` 保存的 `os.Environ()`），地址里的凭据不输出；`fake-ip` 用系统解析器查最多三个节点域名是否落进 198.18.0.0/15；`ports` 只在 fly 没运行时检查。`fly start` 等订阅加载完（最多 10 秒）后打印告警。
- `core.Runtime` 保护 fly 的内核替换 / 读取；上游并发补丁仍要保留，不能用这个外层锁掩盖内核连接线程自己的读写竞争。
- 进程记录含 PID、固定 UTC / C locale 的启动时间和完整命令，启动还持有目录内的锁，避免重复实例或对复用 PID 的其他进程发停止信号。兼容旧 PID 时核对旧后台命令。

| API | 作用 |
|---|---|
| GET /api/info | 本机 ready、订阅状态、generation、当前节点及独立健康记录 |
| GET/POST /api/profiles | 列出全部订阅（含各自的缓存记录）/ 添加并启用；POST 成功才表示已验证并生效 |
| PATCH/DELETE /api/profiles/{id} | 修改一份订阅（改地址先重新验证）/ 删除；`{id}` 也接受名称 |
| PUT /api/profiles/current | 切换到一份已保存的订阅 |
| POST /api/profiles/{id}/update | 更新一份订阅：当前订阅异步，其它同步返回结果 |
| GET/POST /api/subscription | 旧接口，作用于当前订阅：读取设置 / 验证 URL 或本地内容后替换 |
| POST /api/update | 启动现有来源更新，info 报进度 / 错误 |
| GET /api/proxies, PUT /api/select | 简化节点视图 / 手动选择；history 使用目标状态校验后的记录 |
| GET /api/rules | 有效顶层规则和资源条数 |
| GET/PUT /api/routing | 读取 / 整体保存用户规则；GET host 参数解释用户匹配 |
| GET /api/rule-providers/{name} | 搜索缓存内容，q / offset / limit，limit 最大 200 |
| GET/POST/DELETE /api/checks | 查询、启动 latency/sites/browser、取消；GET 还返回独立延迟记录 |
| POST /api/test | 旧接口兼容，最多等 20 秒，仅返回完成的观察；新 UI 使用 checks |
| GET/DELETE /api/connections | 活动连接与十分钟内的程序摘要 / 全部断开；`/api/info` 的 `other_clients` 是其中的非浏览器程序 |
| GET /api/doctor | 环境检查：系统代理、启动环境、节点解析 |

请求与响应的字段见 [API.md](API.md)。所有管理 API 仍只在回环地址、合法 Host / Origin 下使用；响应不缓存。错误脱敏覆盖 HTTP 地址和节点分享 URI，不公开令牌或认证头。

私有数据目录可用绝对路径 FLY_HOME 指定，所有关联命令必须使用同一目录。普通用户按默认 ~/.fly 使用即可。守护进程采用 Unix 接口，当前安装 / GUI 实测范围是 macOS；Windows 不属于支持范围。

## 构建 macOS 通用安装包

在有 Go 和 Xcode 命令行工具的 Mac 上，确认工作区干净、前端导出与当前源码一致，再从仓库根目录运行以下命令。脚本会生成临时目录，完成后打印安装包路径和 SHA-256 校验值。

```sh
scripts/package-macos.sh
```

也可传入空输出目录，例如 `scripts/package-macos.sh ../fly-release`。产物为 `Fly-macOS-universal.pkg`，同时包含 arm64 与 x86_64。构建时读取 `main.go` 的版本号，使用 `-trimpath` 移除构建路径。默认对程序做临时签名，安装包本身不带 Developer ID 签名。脚本支持显式传入证书名称，Apple 公证需另行完成。

安装包将 `Fly.app` 放入「应用程序」，同时安装 `/usr/local/bin/fly`。启动器只负责依次运行 `fly start` 和 `fly ui`。发布前解包检查预安装脚本、包内路径和两个 CPU 架构，在隔离的 HOME 下对实际打包程序运行 `scripts/acceptance/clean_room.py --binary <解包后的程序路径>`。安装包版的版本区链接到 GitHub Releases，源码版仍可检查 Git 上游。
