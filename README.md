# fly

**fly 是运行在 Mac 上的本地代理服务器。** 用命令行启停，在管理网页里选节点、管订阅、改规则、看连接和测网站。前端已经打包进程序，普通用户无需安装 Node.js。

**[新 Mac 第一次用，没有 Chrome、插件或现成代理？从这里开始](docs/FIRST_RUN.md)**

先在 Safari 打开管理页，添加自己的订阅并测试节点。fly 不附带节点，不改系统代理，也不开启 TUN。浏览器要使用 fly，还需单独设置代理。Chrome 插件 Proxy Switcher and Manager 是可选的日常开关。

[▶ 观看 40 秒上手视频 · 从 Safari 到 Chrome](docs/videos/fly-promo-v3.mp4)

![fly 管理页，节点和订阅信息均为演示数据](docs/images/03-dashboard.jpg)

## 第一次用，从这里开始

| 你现在要做什么 | 看这份图文教程 |
|---|---|
| 安装 fly，不知道 Go / 终端怎么用 | **[安装教程：从打开终端到启动成功](docs/INSTALL.md)** |
| 不知道 Proxy Switcher 是什么、在哪里安装、每个框怎么填 | **[插件超详细教程：安装 → 固定图标 → 填参数 → 保存启用 → 验证 → 切回直连](docs/PROXY_SWITCHER.md)** |
| 已经装好，想换节点、排序、测网站、编辑规则 | **[日常使用图文手册](docs/USAGE.md)** |
| 不知道订阅地址要求、下载不通或想导入文件 | **[订阅格式、下载与缓存说明](docs/SUBSCRIPTIONS.md)** |
| 网页打不开、规则不见了、端口不明白 | **[常见问题：按现象一步步排查](docs/FAQ.md)** |
| 想核对测试结果和验证范围 | [QA 清单与验证记录](docs/QA.md) |
| 想修改 Next.js 页面或参与开发 | [开发说明](docs/DEVELOPMENT.md) |

下面是使用 Chrome 插件时的请求路径。

![浏览器、Proxy Switcher 和 fly 的关系](docs/images/00-how-it-works.svg)

## 熟悉命令行的人可以快速开始（macOS）

从源码安装需要 Git、Make、Go 1.26.2 或更高版本，还要能访问 GitHub 仓库和 Go 依赖源。网络不通时，可在[另一台可信的联网 Mac 上编译，再转入匹配芯片的程序](docs/FIRST_RUN.md)。

```sh
git clone https://github.com/justus-xu/fly.git
cd fly
make install
fly start
```

1. 用 Safari 打开 [http://127.0.0.1:7889](http://127.0.0.1:7889)。点「添加订阅」，粘贴能直连的完整链接，或导入已展开节点、无需下载外部资源的本地文件。点「验证并启用」。
2. 选一个节点，打开「诊断」→「当前节点」→「测试当前节点网站」。无需安装插件即可测试。
3. 要让 Chrome 使用 fly，按[首次使用指南](docs/FIRST_RUN.md)临时通过本机代理启动 Chrome，或按[插件图文教程](docs/PROXY_SWITCHER.md)配置日常开关。管理页的「快速上手」或「配置指南」里也可查看「没有 Chrome，或应用商店打不开？」。

## 只有两个本机端口

| 默认地址 | 用途 |
|---|---|
| **`127.0.0.1:7888`** | 浏览器或其他客户端使用的本机 HTTP / SOCKS5 代理 |
| **[http://127.0.0.1:7889](http://127.0.0.1:7889)** | fly 唯一管理网页，不能当代理端口 |

没有额外控制端口，旧 `/panel/` 回到同一个网页。首次订阅成功前，只有管理页可用，代理端口尚未就绪。实际端口改过时，以 `fly status` 和页面显示为准。

## 平时只记这几条

| 命令 / 操作 | 用途 |
|---|---|
| `fly start` | 后台启动，重复执行不会再开一套 |
| `fly ui` | 打开管理网页；选节点、测速、更新和修改订阅都在这里 |
| `fly status` | 看服务器和代理是否就绪 |
| `fly update` | 立即更新当前订阅，`--all` 更新全部；也可在网页点击 |
| `fly sub` | 管理多份订阅：`add` 添加、`list` 列出、`use <名称>` 切换、`rm` 删除 |
| `fly upgrade` | 升级 fly 自己：拉取仓库最新代码、重新构建并安装，运行中会自动重启；`fly upgrade --check` 只检查 |
| `fly connections` | 看哪些程序正在经过 fly：最近 10 分钟的程序、当前连接和流量；只查看，不拦截 |
| `fly doctor` | 检查系统代理、启动环境里的代理变量、节点 DNS 劫持和端口占用；只报告，不修改 |
| `fly restart` | 改启动参数后重启 |
| `fly stop` | 停止服务器。先完全退出临时启动的 Chrome，或把插件切到 **Direct** |

关闭网页或终端不会停止后台服务器。重启电脑后需要再次 `fly start`。

订阅是完整的 Clash 配置时，fly 采用它的代理分组、分流规则、DNS 和 hosts；只有节点的订阅使用 fly 的内置分流。订阅里的系统代理、TUN 和额外端口不会开启。可以在「规则」页的「自定义规则」添加优先执行的域名 / IP 规则。只有交给 fly 的请求才会经过规则；查看 IP 时也可能命中直连。

fly 只监听本机地址，也不设置系统代理，所以只有被明确指向它的程序才会经过它。想知道到底是谁在用：`fly connections` 列出最近 10 分钟经过 fly 的程序，`fly status` 发现浏览器以外的程序时会直接提示一行。fly 只提示，不会阻止任何程序；`fly doctor` 会指出是系统代理、启动环境里的代理变量，还是别的代理工具在把流量送进来。

「本机代理已启动」只说明监听就绪。手动延迟测 Google 204；常用网站需要单独测试，403 / 429 与连接失败分开显示。详细操作和每种故障的恢复步骤都在手册里。

## 数据与许可

配置、缓存和日志位于 `~/.fly/`；可用绝对路径 FLY_HOME 指定独立目录。在线订阅及其规则资源默认每 24 小时更新，文件需重新导入。更换来源先验证，失败保留旧配置；缓存按来源隔离，规则单独保存。`make uninstall` 保留这些数据。

**订阅链接、配置和缓存含凭据，请勿公开分享。** fly 不提供隐藏进程或绕过终端安全检测的功能。

内嵌 [mihomo](https://github.com/MetaCubeX/mihomo) 内核；GeoIP、GeoSite 和 ASN 基础数据随程序提供，订阅规则资源仍按需下载。ASN 数据来自 [MetaCubeX meta-rules-dat](https://github.com/MetaCubeX/meta-rules-dat/releases/tag/latest)。项目采用 AGPL-3.0，见 [LICENSE](LICENSE)。
