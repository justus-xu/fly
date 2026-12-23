# 从源码构建和安装 fly

如果只想在 Mac 上使用 fly，请先看[安装包教程](INSTALL.md)。本文适合要修改代码、跟踪仓库分支或自行编译程序的开发者。下文以 macOS 为例，Windows 不支持此后台服务。

构建 Go 程序需要 Git、Make 和 Go 1.26.2 或更高版本。仓库已经包含静态管理页，仅在修改前端时才需要 [Node.js 和 npm](DEVELOPMENT.md#修改并构建前端)。

## 准备开发环境

按 `⌘ + 空格`，输入「终端」并按回车。逐条执行命令，遇到报错先排查当前步骤。

### 安装 Git 和 Make

运行 Apple 命令行工具安装程序，按窗口提示完成安装。已经安装过的用户可以直接检查版本，无需另装完整 Xcode。

```sh
xcode-select --install
```

安装结束后重新打开终端，确认这两条命令能打印版本信息。

```sh
git --version
make --version
```

### 安装 Go

1. 打开苹果菜单 →「关于本机」，查看芯片或处理器。
2. 在 [Go 官方下载页](https://go.dev/dl/)选择 macOS 安装包。Apple 芯片选 ARM64，Intel 处理器选 AMD64。最低版本见 [go.mod](../go.mod)。
3. 双击 Go 的 `.pkg` 完成安装，关闭旧终端窗口，重新打开并执行 `go version`。

示例输出为 `go version go1.26.2 darwin/arm64`。Intel Mac 的结尾为 `darwin/amd64`。若提示 `command not found: go`，检查 Go 安装是否成功，确认新终端已加载路径。

## 获取源码

选择一个准备长期保留的位置，后续 `fly upgrade` 会用到这个目录。下面以当前用户主目录下的 `Projects` 为例。

```sh
mkdir -p "$HOME/Projects"
cd "$HOME/Projects"
git clone https://github.com/justus-xu/fly.git
cd fly
pwd
```

最后一行路径应以 `/Projects/fly` 结尾。已配置 SSH 的开发者也可以使用 `git@github.com:justus-xu/fly.git` 作为克隆地址。

| 遇到的提示 | 处理方式 |
|---|---|
| `Repository not found` 或要求登录 | 核对仓库地址和账号访问权限 |
| `Authentication failed` | 使用已配置的 GitHub CLI、SSH 或访问令牌。不要把令牌写入问题反馈 |
| `destination path 'fly' already exists` | 保留原目录。确认它就是本项目后，用 `cd "$HOME/Projects/fly"` 进入 |
| 连接超时或 Go 依赖下载失败 | 检查网络，或[在另一台 Mac 上提前编译](#在另一台-mac-上提前编译) |

## 编译和安装命令

在仓库根目录执行 `make install`。首次构建需要下载 Go 依赖。只想在当前目录生成可执行文件时，改用 `make build` 并运行 `./fly version`。

```sh
make install
command -v fly
fly version
```

`make install` 只安装命令行程序。默认优先使用可写的 `/opt/homebrew/bin`，否则使用 `$(go env GOPATH)/bin`。核对「已安装到」后的实际路径与 `command -v fly` 的结果。若本机还有安装包版，用 `type -a fly` 查找各个副本，确认正在调用目标版本。安装包使用 `/usr/local/bin/fly`，请避免让源码安装覆盖它。

### 终端找不到 fly

若实际安装在 Go 的目录，以下命令会把它加入当前终端的搜索路径，并为以后的 zsh 登录会话保存路径。只执行一次。

```sh
export PATH="$(go env GOPATH)/bin:$PATH"
printf '\nexport PATH="%s/bin:$PATH"\n' "$(go env GOPATH)" >> "$HOME/.zprofile"
fly version
```

使用自定义目录时，如 `make install DEST="$HOME/.local/bin"`，请把该目录加入 PATH。PATH 只决定终端从哪儿查找命令。

## 在另一台 Mac 上提前编译

新电脑无法访问 GitHub 或 Go 依赖源时，可以在另一台能联网的可信 Mac 上构建。两台机器分别运行 `uname -m`，选择相同架构的构建机。Apple 芯片通常显示 `arm64`，Intel 显示 `x86_64`。

构建机按上文准备开发环境并获取源码，在仓库根目录执行以下命令。

```sh
make build
shasum -a 256 ./fly
```

只把生成的 `fly` 程序传到新 Mac 的「下载」目录。避免覆盖已有文件，也不要复制他人的 `~/.fly/`。在新 Mac 上计算校验值，与构建机输出逐字核对。

```sh
cd "$HOME/Downloads"
shasum -a 256 ./fly
```

确认文件来自可信构建机且两边校验值相同后，如果传输过程中丢失了执行权限，可执行 `chmod u+x ./fly`。下文在程序目录用 `./fly` 代替 `fly`。如果设备管理策略限制运行，请联系管理员。

## 启动并验证

先停止其他已运行的 fly 副本，再启动新程序。

```sh
fly start
fly ui
```

看到「已在后台启动」或「已在运行」后，可从默认浏览器或 Safari 打开[本机管理页](http://127.0.0.1:7889)。没有订阅时也能打开。接着[添加订阅并测试](INSTALL.md#第一次添加订阅)。遇到启动告警时用 `fly doctor` [检查环境](FAQ.md#和-clash-verge-同时开着会怎样)。

关闭终端或网页不会停止后台服务。重启电脑后需重新运行 `fly start`。停用前将插件切到 Direct，或退出临时配置代理的浏览器，再执行 `fly stop`。

## 升级源码版

升级前请先把插件切换到 Direct，或退出临时使用 fly 的 Chrome。仅从另一台 Mac 转入程序的用户，应在原构建机更新源码，重新构建并核对文件后，再停用并替换本机程序。通过安装包安装的用户请[下载新版安装包](INSTALL.md#升级或重装)。

### 跟踪当前分支的上游

`fly upgrade --check` 只检查更新。需要安装新版本时执行以下命令。

```sh
fly upgrade
```

命令会从构建时的代码目录检查上游，快进更新后重新构建并替换程序，保留配置、缓存及旧程序 `fly.bak`。已运行的服务会自动重启。源码目录有未提交的改动时，先处理修改再升级。使用指定源码目录可运行 `fly upgrade --dir "$HOME/Projects/fly"`。

### 手动更新

先检查工作区。

```sh
cd "$HOME/Projects/fly"
git status --short
```

有输出时，先保存或提交自己的修改。工作区干净后再更新。若安装时设置了 `DEST`，此处也要传入同一目录。

```sh
git pull --ff-only
make install
fly restart
fly status
```

刷新管理页，确认服务和订阅正常后，再切回 Manual Proxy。直接使用仓库中的静态资源即可。若改了前端，先按[开发说明](DEVELOPMENT.md#修改并构建前端)重新导出。

## 卸载源码版

1. 将插件切到 Direct，或退出临时使用代理的 Chrome。
2. 运行 `command -v fly`，核对要停用的程序路径。执行 `fly stop`。如果已经停止，可继续卸载。
3. 回到原仓库，核对安装目录后执行卸载。手动转入的程序只需在停用后移除该程序文件。

   ```sh
   cd "$HOME/Projects/fly"
   make uninstall
   ```

4. `make uninstall` 只移除当前 Makefile 选定的程序，保留 `~/.fly/`。如果安装时指定了目录，卸载时用相同参数，例如 `make uninstall DEST="$HOME/.local/bin"`。
5. 运行 `type -a fly` 检查其他副本。浏览器插件可停留在 Direct，如需移除请在 `chrome://extensions/` 中核对扩展名称。移除插件可能清除其设置。

个人配置和缓存可能含有订阅凭据，请勿上传到仓库或作为故障附件公开分享。

[返回开发说明](DEVELOPMENT.md) · [日常使用](USAGE.md) · [常见问题](FAQ.md)
