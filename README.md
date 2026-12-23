# Fly

在 Mac 上用浏览器管理订阅、切换节点、设置分流规则，查看哪些程序正在使用代理。Fly 只在本机运行，不改系统代理，不开启 TUN。

**[下载 macOS 通用安装包](https://github.com/justus-xu/fly/releases/latest/download/Fly-macOS-universal.pkg)**　·　[安装教程](docs/INSTALL.md)　·　[首次使用](docs/FIRST_RUN.md)　·　[版本与校验值](https://github.com/justus-xu/fly/releases/latest)

适用于 macOS 12 及以上版本，同时支持 Apple 芯片和 Intel。双击安装包，安装完成后在「应用程序」中打开 **Fly**。无需安装开发工具。

> 当前安装包未经 Apple Developer ID 签名和公证。安装前请核对[下载来源和校验值](docs/INSTALL.md#安装并打开-fly)。已有旧版或其他同名程序时，请先看[升级或重装](docs/INSTALL.md#升级或重装)。

## 42 秒上手

https://github.com/user-attachments/assets/9829fe74-62c6-49f9-bb5b-dc2223faf3d9

<details>
<summary>播放器加载失败？展开观看完整动图</summary>

![从安装 Fly 到测试并配置浏览器的完整操作](docs/images/fly-promo-v4.gif)

</details>

[下载高清视频（MP4）](https://github.com/justus-xu/fly/releases/latest/download/fly-promo-v4.mp4) · [查看图文步骤](docs/FIRST_RUN.md)

## 第一次使用

1. **打开 Fly**。默认浏览器会打开管理页，也可以在 Safari 访问 [127.0.0.1:7889](http://127.0.0.1:7889)。
2. **添加自己的订阅**。粘贴订阅链接或导入本地配置，选择节点，在「诊断」里测试网站。Fly 不附带节点。
3. **连接浏览器**。还没装 Chrome 或者打不开应用商店，可以先在「配置指南」里复制下载或启动命令。想随时切回直连，再按需配置浏览器插件。

![Fly 管理页，节点和订阅信息均为演示数据](docs/images/03-dashboard.jpg)

## 操作手册

| 我想做什么 | 查看说明 |
|---|---|
| 安装、升级或卸载 Fly | [Mac 安装教程](docs/INSTALL.md) |
| 在没有 Chrome、插件或现成代理的 Mac 上起步 | [首次使用指南](docs/FIRST_RUN.md) |
| 安装 Proxy Switcher，在 Chrome 中切换代理与直连 | [插件图文教程](docs/PROXY_SWITCHER.md) |
| 管理订阅、选择节点、设置规则、查看连接或诊断网络 | [日常使用手册](docs/USAGE.md) |
| 确认订阅格式、导入本地文件或排查下载问题 | [订阅说明](docs/SUBSCRIPTIONS.md) |
| 解决打不开网页、网络异常或端口冲突 | [常见问题](docs/FAQ.md) |
| 从源码构建、修改界面或运行测试 | [开发说明](docs/DEVELOPMENT.md) · [源码安装](docs/BUILD_FROM_SOURCE.md) · [验证记录](docs/QA.md) |

## 浏览器如何接入

![浏览器、Proxy Switcher 和 fly 的关系](docs/images/00-how-it-works.svg)

## 只有两个本机端口

| 默认地址 | 用途 |
|---|---|
| **`127.0.0.1:7888`** | 浏览器或其他客户端使用的本机 HTTP / SOCKS5 代理 |
| **[http://127.0.0.1:7889](http://127.0.0.1:7889)** | fly 唯一管理网页，不能当代理端口 |

没有额外控制端口，旧 `/panel/` 回到同一个网页。首次订阅成功前，只有管理页可用，代理端口尚未就绪。实际端口改过时，以 `fly status` 和页面显示为准。

## 常用命令（可选）

| 命令 / 操作 | 用途 |
|---|---|
| `fly start` | 后台启动，重复执行不会再开一套 |
| `fly ui` | 打开管理网页；选节点、测速、更新和修改订阅都在这里 |
| `fly status` | 看服务器和代理是否就绪 |
| `fly update` | 立即更新当前订阅，`--all` 更新全部；也可在网页点击 |
| `fly sub` | 管理多份订阅：`add` 添加、`list` 列出、`use <名称>` 切换、`rm` 删除 |
| `fly upgrade` | 仅用于源码版。安装包版请[下载新版并重装](docs/INSTALL.md#升级或重装) |
| `fly connections` | 看哪些程序正在经过 fly：最近 10 分钟的程序、当前连接和流量；只查看，不拦截 |
| `fly doctor` | 检查系统代理、启动环境里的代理变量、节点 DNS 劫持和端口占用；只报告，不修改 |
| `fly restart` | 改启动参数后重启 |
| `fly stop` | 停止服务器。先完全退出临时启动的 Chrome，或把插件切到 **Direct** |

关闭网页或终端不会停止后台服务器。重启电脑后，再次双击「应用程序」里的 Fly 即可。

订阅是完整的 Clash 配置时，fly 采用它的代理分组、分流规则、DNS 和 hosts；只有节点的订阅使用 fly 的内置分流。订阅里的系统代理、TUN 和额外端口不会开启。可以在「规则」页的「自定义规则」添加优先执行的域名 / IP 规则。只有交给 fly 的请求才会经过规则；查看 IP 时也可能命中直连。

fly 只监听本机地址，也不设置系统代理，所以只有被明确指向它的程序才会经过它。想知道到底是谁在用：`fly connections` 列出最近 10 分钟经过 fly 的程序，`fly status` 发现浏览器以外的程序时会直接提示一行。fly 只提示，不会阻止任何程序；`fly doctor` 会指出是系统代理、启动环境里的代理变量，还是别的代理工具在把流量送进来。

「本机代理已启动」只说明监听就绪。手动延迟测 Google 204；常用网站需要单独测试，403 / 429 与连接失败分开显示。详细操作和每种故障的恢复步骤都在手册里。

## 数据与许可

配置、缓存和日志位于 `~/.fly/`；可用绝对路径 FLY_HOME 指定独立目录。在线订阅及其规则资源默认每 24 小时更新，文件需重新导入。更换来源先验证，失败保留旧配置；缓存按来源隔离，规则单独保存。按[卸载说明](docs/INSTALL.md#卸载并保留订阅)移除程序会保留这些数据。

**订阅链接、配置和缓存含凭据，请勿公开分享。** fly 不提供隐藏进程或绕过终端安全检测的功能。

内嵌 [mihomo](https://github.com/MetaCubeX/mihomo) 内核；GeoIP、GeoSite 和 ASN 基础数据随程序提供，订阅规则资源仍按需下载。ASN 数据来自 [MetaCubeX meta-rules-dat](https://github.com/MetaCubeX/meta-rules-dat/releases/tag/latest)。项目采用 AGPL-3.0，见 [LICENSE](LICENSE)。
