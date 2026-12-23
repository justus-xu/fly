# 在 Mac 上安装 fly

**[下载 Fly 通用安装包](https://github.com/justus-xu/fly/releases/latest/download/Fly-macOS-universal.pkg)** · [查看最新版本](https://github.com/justus-xu/fly/releases/latest) · [下载校验值 SHA256SUMS](https://github.com/justus-xu/fly/releases/latest/download/SHA256SUMS)

适用于 **macOS 12 及以上版本**。Apple 芯片和 Intel Mac 使用同一个安装包。无需安装开发工具，第一次配置可直接用 Safari。请准备自己的 Clash / Mihomo 订阅链接或文件，fly 不提供节点。

## 安装并打开 Fly

1. 从上方链接下载 `Fly-macOS-universal.pkg`。如果这台 Mac 已安装过 fly，或已有同名命令（例如 Fly.io），安装前先看[升级或重装](#升级或重装)。
2. 在「下载」中双击安装包，按 macOS 安装器的提示操作。系统可能要求管理员授权。
3. 打开「访达」→「应用程序」，双击 **Fly**。它会启动后台服务，并在默认浏览器打开管理页。

如果网页没有自动打开，可用 Safari 访问 [http://127.0.0.1:7889](http://127.0.0.1:7889)。改过端口时，以 `fly status` 显示的管理地址为准。

**如果 macOS 提示无法验证开发者**，请先停下来核对来源。当前安装包尚未使用 Apple Developer ID 签名，也未经过 Apple 公证。请确认下载自 [justus-xu/fly 的发布页](https://github.com/justus-xu/fly/releases/latest)，参照 [Apple 关于在 Mac 上安全打开 App 的说明](https://support.apple.com/zh-cn/102445)处理系统提示。来源不明、校验不符、文件损坏或系统提示有害时，请勿安装。受管理的 Mac 请联系管理员。

<details>
<summary>如何核对下载的文件？</summary>

按 `⌘ + 空格`，搜索并打开「终端」。如果文件保存在默认的「下载」目录且未改名，粘贴以下命令并按回车。

```sh
shasum -a 256 "$HOME/Downloads/Fly-macOS-universal.pkg"
```

从同一版本的发布页下载 `SHA256SUMS`，用文本编辑器打开，对照安装包对应的整串校验值。两者应完全一致。校验值可以帮助核对文件内容，不能代替开发者签名或公证。

</details>

## 第一次添加订阅

1. 在「概览」点 **添加订阅**。选择「在线链接」并粘贴完整订阅地址，或选择「本地文件」导入已下载的配置。
2. 点 **验证并启用**，等页面显示「本机代理已启动」和节点列表。选择一个节点，也可以保留「自动选择」。
3. 打开「诊断」→「当前节点」→「测试当前节点网站」。测试由 fly 发起，暂时不需要 Chrome 或浏览器插件。

![首次打开 fly 管理页](images/01-first-run.jpg)

若链接打不开，可从可信设备私下传入含实际节点的文件，最大 8 MiB。只引用远程节点或规则集的配置仍可能需要联网。详见[首次使用指南](FIRST_RUN.md)和[订阅格式说明](SUBSCRIPTIONS.md)。

## 让浏览器使用 fly

Fly 不会修改系统代理。要让 Chrome 流量经过 fly，请按 [Proxy Switcher 图文教程](PROXY_SWITCHER.md)配置插件。没有 Chrome 或应用商店打不开时，参见[新 Mac 首次使用指南](FIRST_RUN.md)。

| 要做的事 | 默认地址 |
|---|---|
| 打开管理页、切换节点 | [http://127.0.0.1:7889](http://127.0.0.1:7889) |
| 在插件里填写 HTTP 和 SSL 代理 | 主机 `127.0.0.1`，端口 `7888`，类型选 HTTP |

配置好后，在 Chrome 中打开一个网页，到管理页的「连接」查看请求是否经过 fly。

## 日常使用和停止

双击「应用程序」中的 **Fly** 即可再次打开管理页。关闭网页或终端后，服务仍会在后台运行。Fly 不添加开机自启项，重启 Mac 后请再打开一次 Fly。

**要停止服务**，请先将插件切到 Direct（直连），或退出临时使用代理的浏览器。按 `⌘ + 空格` 搜索「终端」，打开后输入以下命令并按回车。

```sh
fly stop
```

安装包同时提供 `/usr/local/bin/fly`。如果终端提示找不到命令，可用 `/usr/local/bin/fly stop`。其他常用命令有 `fly start`、`fly ui`、`fly status` 和 `fly doctor`，详见[日常使用手册](USAGE.md)。

## 升级或重装

1. 先切回直连，停止旧服务。已有多个版本时，在终端用 `type -a fly` 查看路径，用 `command -v fly` 确认当前命令指向。请用原来启动此项目的程序执行 `fly stop`。若命令指向其他工具，请勿对它执行停止操作。
2. 从[发布页](https://github.com/justus-xu/fly/releases/latest)下载新版安装包，或用同一版本的安装包重装。双击安装，保留 `~/.fly/` 中的订阅、规则和缓存。
3. 在「应用程序」中再次打开 **Fly**，确认节点加载成功，再恢复浏览器代理设置。

**留意同名程序。** 如果 `/usr/local/bin/fly` 已属于其他工具（例如 Fly.io），安装器会避免覆盖它。请先确认原程序的用途和安装位置，遇到冲突时不要直接删除。旧源码版也可能保留在其他目录，安装完成后可用 `/usr/local/bin/fly version` 确认安装包版本。

`fly upgrade` 只适用于[从源码安装的版本](BUILD_FROM_SOURCE.md#升级源码版)。管理页的「更新订阅」只更新订阅内容。

## 卸载并保留订阅

1. 先切回直连，运行 `/usr/local/bin/fly stop` 停止安装包版的服务。
2. 在「访达」→「应用程序」中，将 `Fly.app` 移到废纸篓。
3. 在「访达」按 `⇧ + ⌘ + G`，输入 `/usr/local/bin`。确认 `fly` 属于本项目的安装包后，只将这个文件移到废纸篓。系统可能要求管理员授权。
4. 如曾安装源码版，另见[卸载源码版](BUILD_FROM_SOURCE.md#卸载源码版)。浏览器插件可以保留在 Direct，或在 `chrome://extensions/` 中移除。

保留 `~/.fly/` 即可在重装后继续使用原配置。这个目录可能含有订阅地址和凭据，请勿公开分享。

[返回首页](../README.md) · [常见问题](FAQ.md) · [从源码构建](BUILD_FROM_SOURCE.md)
