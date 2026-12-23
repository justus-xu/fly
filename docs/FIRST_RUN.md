# 新 Mac 第一次用 fly

**没有现成的代理、Chrome 或插件，也可以先用 Safari 配好 fly。** 你需要一个可运行的 fly 程序，以及一份自己的订阅，里面至少有一个当前网络能连接的节点。

| 你卡在这里 | 先做这件事 |
|---|---|
| 还没装 fly，GitHub 或 Go 依赖下载不了 | 在能联网的可信 Mac 上提前编译，见下方准备步骤 |
| 已经装好 fly，订阅链接打不开 | 在 Safari 打开本机管理页，导入包含节点的本地文件 |
| 没有 Chrome | 先试 [Google 中国的 Mac 下载页](https://www.google.cn/chrome/?platform=mac&standalone=1) |
| 有 Chrome，应用商店打不开 | 节点测通后，在本机「配置指南」里复制启动命令 |
| 只想浏览网页，不想装插件 | 可以临时启动 Chrome，或使用 Firefox 内置的代理设置 |

## 1. 准备 fly

**已经能在终端运行 `fly start` 的人，直接跳到第 2 步。** 如果 GitHub 和 Go 依赖源能直接访问，请按[安装教程](INSTALL.md)操作。

如果新电脑下载不了源码或依赖，在另一台**芯片架构相同**、能访问这些服务的可信 Mac 上，准备好 Git、Make 和 Go 1.26.2 或更高版本。两台 Mac 可分别运行 `uname -m` 核对，Apple 芯片通常为 `arm64`，Intel 为 `x86_64`。在能联网的 Mac 上执行以下命令。

```sh
git clone https://github.com/justus-xu/fly.git
cd fly
make build
shasum -a 256 ./fly
```

把生成的 **fly 可执行文件** 传到新 Mac 的「下载」目录。不要覆盖已有安装，也不要拷贝他人的 `~/.fly` 配置。新 Mac 执行以下命令，核对两边输出的校验值完全一致。

```sh
cd "$HOME/Downloads"
shasum -a 256 ./fly
```

确认来源可信后，若传输时丢失了执行权限，可执行 `chmod u+x ./fly`。接下来在这个目录中用 `./fly start`、`./fly ui` 代替下文的命令。若设备管理策略限制运行，请联系管理员。

## 2. 用 Safari 导入订阅，测通节点

```sh
fly start
fly ui
```

1. 第二条命令用默认浏览器打开管理页，也可以直接在 Safari 打开 [http://127.0.0.1:7889](http://127.0.0.1:7889)。
2. 选「添加订阅」。能直连服务商时粘贴订阅链接，点「验证并启用」。
3. 链接打不开时，在能访问服务商的可信设备上下载完整配置并私下传到本机。选「本地文件」，导入包含实际节点的 YAML 或节点链接文本。只有远程节点来源或远程规则集地址的文件，首次导入仍可能需要联网。详见[订阅说明](SUBSCRIPTIONS.md)。
4. 等到「本机代理已启动」，选择一个节点，在「诊断」里点「测试当前节点网站」，再测「浏览器分流」。后者会经过本机代理端口。两个测试都不需要安装插件。

**如果还没有能连通的节点，先解决订阅或节点问题。** 管理页能打开只说明本机服务在运行。诊断通过也要单独验证下载站和商店是否可达。

![首次打开管理页时的操作顺序](images/01-first-run.jpg)

## 3. 下载 Chrome

已有 Chrome 可直接看第 4 步。先用 Safari 打开 [Google 中国 Chrome 官方下载页](https://www.google.cn/chrome/?platform=mac&standalone=1)。不同网络对网页和安装包下载地址的可达性可能不同。

**网页或安装包下载失败时**，回到 fly「概览」的「本机代理」卡片，点「配置指南」，展开「没有 Chrome，或应用商店打不开？」。点击「复制下载命令」，粘贴到 Mac 终端并回车。命令只让这次下载使用 fly，无需修改系统代理。也可在其他可信设备上从 Google 下载 Mac 的磁盘映像，再传到本机。

下方示例使用默认代理端口 **7888**。改过端口时，优先复制管理页里的命令。命令使用 curl 7.83 或更高版本，避免覆盖同名文件。

```sh
curl -q -fL --proto "=https" --noproxy "" --proxy http://127.0.0.1:7888 --no-clobber --remove-on-error -o "$HOME/Downloads/googlechrome-fly.dmg" https://dl.google.com/chrome/mac/universal/stable/GGRO/googlechrome.dmg
```

打开「下载」中的磁盘映像，将 Google Chrome 拖到「应用程序」。若下载命令报错，请查看终端提示和 fly「连接」页，确认 `dl.google.com` 的分流路径。

## 4. 让 Chrome 使用 fly

先用 Chrome 打开 [Proxy Switcher and Manager 官方商店页](https://chromewebstore.google.com/detail/proxy-switcher-and-manage/onnfghpihccifgojkpnnncpagjcdbjod)。能安装时，直接按[图文教程](PROXY_SWITCHER.md)配置即可。

**商店打不开或扩展下载失败时**，可临时让整个 Chrome 进程通过 fly 访问网站。这样只影响本次 Chrome 会话，其他应用和系统代理设置不会改变。

1. 保存正在编辑的内容，在 Chrome 按 **⌘Q 完全退出**。只关闭窗口时，已有进程可能忽略新参数。
2. 在 fly 同一处点击「复制启动命令」，粘贴到终端并回车。也可以直接用下面的默认端口示例。

```sh
open -a "Google Chrome" --args --proxy-server=http://127.0.0.1:7888 https://chromewebstore.google.com/detail/proxy-switcher-and-manage/onnfghpihccifgojkpnnncpagjcdbjod
```

3. 在日常使用的 Chrome 个人资料中完成安装。只想临时浏览时可以跳过安装，直接打开网页。
4. 再按 **⌘Q** 退出，从「应用程序」正常打开 Chrome，临时参数就会失效。装好插件后，按[图文教程](PROXY_SWITCHER.md)选择 Manual Proxy，把 HTTP 和 SSL 都设为 `127.0.0.1`、端口 `7888`，保存并启用。
5. 用 Chrome 新开目标网页，在 fly「连接」中确认请求经过了本机代理。停止 fly 前，把插件切到 Direct，或彻底退出临时启动的 Chrome。

![本机配置指南中的下载与启动命令](images/24-chrome-first-run.jpg)

如果 Chrome 由单位管理，遵守设备的扩展和网络政策。请从官方商店安装插件。普通 macOS 用户无法直接安装自行托管的扩展包，详见 [Chrome 官方分发说明](https://developer.chrome.com/docs/extensions/how-to/distribute?hl=zh-CN)。

## 也可以使用 Firefox

已有 Firefox 时，可在「设置」中搜索「网络设置」，打开连接设置并记下原选项。选择「手动配置代理」，HTTP 代理填 `127.0.0.1`，端口填 `7888`，勾选「也将此代理用于 HTTPS」，对 `localhost, 127.0.0.1` 不使用代理。保存后新开网页验证。停止 fly 前，恢复原来的连接设置。

[Firefox 连接设置](https://support.mozilla.org/zh-CN/kb/connection-settings-firefox) · [Chrome 临时启动参数](https://www.chromium.org/developers/how-tos/run-chromium-with-flags/) · [Chrome 代理说明](https://chromium.googlesource.com/chromium/src/+/HEAD/net/docs/proxy.md) · [日常操作手册](USAGE.md) · [常见问题](FAQ.md)
