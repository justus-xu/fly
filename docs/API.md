# 管理 API

管理网页是静态导出的单页，所有数据都来自同源的 `/api/*`。接口只在回环地址监听，并校验 `Host` 与 `Origin`，所以页面必须由 fly 自己提供（`http://127.0.0.1:7889`），不能从别的端口或域名调用。

通用约定：

- 请求与响应都是 JSON；请求体上限约 16 MiB（容纳一份粘贴的订阅）。
- 失败时返回 4xx / 5xx，**正文是纯文本的中文说明**，可直接展示给用户。说明里的订阅地址、节点分享链接和认证头都已脱敏，前端不必再处理。
- `409`：内核正在启动，或已有一次订阅变更在进行中。所有订阅变更一次只允许一个。
- `404`：`{id}` 对应的订阅不存在（按 id 查找，再按名称查找，名称不区分大小写）。
- 改动订阅的接口是同步的：响应成功才代表新配置已经生效并写入磁盘，最长约 90 秒，请显示进行中状态。刷新当前订阅的接口例外，见下文。

## 订阅

fly 保存多份订阅（下文称 profile），同一时间只有一份在使用（`current`）。

### `GET /api/profiles`

列出全部订阅。没有任何订阅时 `profiles` 是空数组、`current` 是 `null`。

```json
{
  "profiles": [
    {
      "id": "cc86d8872b",
      "name": "OneCat",
      "url": "https://example.com/link/…?clash=3",
      "imported": false,
      "host": "example.com",
      "download_proxy": "",
      "user_agent": "",
      "insecure_tls": false,
      "refresh_hours": 24,
      "updated": 1792900000,
      "current": true,
      "error": "",
      "info": {
        "used": 1460288880, "total": 322122547200, "expire": 1773014400,
        "fetched_at": 1792900000, "nodes": 25, "skipped": 0,
        "title": "OneCat", "home": "https://example.com", "refresh_hint": 24
      }
    }
  ],
  "current": { "...": "与 profiles 中 current 为 true 的那一项相同" },
  "updating": false
}
```

| 字段 | 说明 |
|---|---|
| `id` | 稳定的短标识，所有 `{id}` 接口都接受它，也接受 `name` |
| `name` | 显示名称，不能与其它订阅重名 |
| `url` | 在线订阅地址；本地导入为空字符串。包含账户凭据，展示时请打码 |
| `imported` | 是否本地导入（粘贴或上传的文件） |
| `host` | 地址里的域名；本地导入为「本地文件」，未设置为「未设置」 |
| `download_proxy` | 备用下载代理，可空 |
| `user_agent` | 下载时的 User-Agent，空表示 `clash.meta/fly` |
| `insecure_tls` | 是否接受无效 / 自签名证书，默认关闭 |
| `refresh_hours` | 自动更新间隔（小时），`0` 表示不自动更新；本地导入始终不自动更新 |
| `updated` | 最近一次成功更新的时间（Unix 秒），没有过则为缺省 |
| `current` | 是否正在使用 |
| `error` | 最近一次**后台**自动更新失败的说明，成功后清空；正在使用的订阅改看 `/api/info` 的 `last_err` |
| `info` | 最近一次接受的内容记录，从未成功过则为缺省 |
| `info.nodes` / `info.skipped` | 解析出的节点数 / 跳过的不支持节点数 |
| `info.used` / `info.total` / `info.expire` | 服务商给的流量与到期（字节、字节、Unix 秒），没有则为 `0` |
| `info.fetched_at` | 最近一次成功下载的时间（Unix 秒） |
| `info.dns_applied` / `info.groups` | 订阅记录中的 DNS 采用情况和分组数 |
| `info.title` / `info.home` / `info.refresh_hint` | 服务商通过响应头给的名称、主页和建议更新间隔（小时），没有则缺省 |
| `updating` | 是否有一次订阅变更或刷新在进行中 |

### `POST /api/profiles`

添加一份订阅并立即启用。fly 会先下载（或读取粘贴的内容）、校验、启用，全部成功才保存。

```json
{ "name": "OneCat", "url": "https://example.com/link/…?clash=3", "refresh_hours": 24 }
```

本地导入用 `content` 代替 `url`，`url` 留空即可：

```json
{ "name": "本地", "content": "proxies:\n- {name: 节点, type: ss, …}\n" }
```

可选字段：`download_proxy`、`user_agent`、`insecure_tls`。`refresh_hours` 省略时为 24。`name` 省略时使用服务商给的名称，否则使用域名。

成功返回 `200 {"ok":true,"id":"…","message":"订阅已验证并启用"}`。失败时什么都不保存，正在使用的订阅不受影响。

### `PATCH /api/profiles/{id}`

修改一份已保存的订阅。请求字段与添加相同，按**整体替换**理解：`name`、`url`、`download_proxy`、`user_agent`、`insecure_tls` 都以本次请求为准（省略即清空）；只有 `refresh_hours` 省略时保留原值。

- 只改名称、代理等设置：直接保存，运行中的配置不变。
- 改了地址：重新下载并校验，失败则原地址保留。
- 本地导入带 `content`：重新校验并替换内容。
- 改的是正在使用的订阅：校验通过后热重载；改其它订阅不会影响正在运行的那一份。

成功返回 `200 {"ok":true,"id":"…","message":"订阅已保存"}`。

### `PUT /api/profiles/current`

切换到一份已保存的订阅：`{"id":"cc86d8872b"}`，也可以用 `{"name":"OneCat"}`。

下载失败时使用该订阅自己上次的缓存并照常切换，详情见 `/api/info` 的 `last_err`；连缓存也没有时返回错误，当前订阅不变。

### `DELETE /api/profiles/{id}`

删除一份订阅及其缓存。删除正在使用的那份时，会自动切到剩下的一组里的第一份；删掉最后一份则停止代理。

### `POST /api/profiles/{id}/update`

立即更新一份订阅。

- 目标不是当前订阅：同步完成，成功返回 `200 {"ok":true,"message":"订阅已更新"}`，失败直接返回错误说明，并记入该订阅的 `error`。不会重载内核。
- 目标是当前订阅：与 `POST /api/update` 相同，立即返回 `200 {"ok":true,"message":"已开始刷新"}`，结果通过 `/api/info` 的 `updating` / `update_err` / `last_err` 轮询。

本地导入没有可更新的来源，返回 `400`。

## 连接

谁在用 fly。fly 只报告，从不阻止任何程序；断开连接只在用户主动点了时发生。

### `GET /api/connections`

当前经过代理的连接，以及最近十分钟内经过代理的程序。后台每 100 毫秒看一次连接，所以只活几百毫秒的短连接也能记到打开它的程序名下。

```json
{
  "active": 2,
  "upload_total": 1536,
  "download_total": 0,
  "connections": [
    {
      "id": "5d420a9d-86a9-40df-9c29-0496caf5fcc2",
      "process": "curl",
      "browser": false,
      "network": "tcp",
      "source": "127.0.0.1:56128",
      "destination": "example.com:443",
      "host": "example.com",
      "rule": "RuleSet (Google)",
      "chain": ["HKG G", "♻️ 自动选择", "🚀 Proxy", "NCloud"],
      "upload": 1024,
      "download": 512,
      "start": "2026-12-22T10:46:08.908238+08:00"
    }
  ],
  "clients": [
    {
      "process": "curl",
      "browser": false,
      "connections": 1,
      "peak": 3,
      "traffic": 12288,
      "last_seen": "2026-12-22T10:46:41+08:00",
      "hosts": ["example.com", "www.google.com"]
    }
  ]
}
```

| 字段 | 说明 |
|---|---|
| `active` | 当前活动连接数 |
| `upload_total` / `download_total` | 本次运行以来的累计流量（字节） |
| `connections` | 活动连接，最新的在前，最多 300 条；`active` 大于数组长度表示有省略 |
| `process` | 打开这条连接的程序，如 `curl`、`opencode`、`Google Chrome`；查不到时为「未知程序」 |
| `browser` | 是否浏览器（Chrome、Safari、Firefox、Edge 等，按程序的可执行文件名判断） |
| `network` | `tcp` / `udp` |
| `source` | 本机一端的地址（IP 加端口） |
| `destination` / `host` | 目标地址 / 目标域名；没有域名时 `host` 就是地址 |
| `rule` | 命中的规则，如 `RuleSet (Google)`、`GeoIP (CN)`、`Match`；没有则为空字符串 |
| `chain` | 经过的节点和分组，**从出口节点到规则指向的那个分组**，如 `["HKG G", "♻️ 自动选择", "🚀 Proxy"]`；要显示成「🚀 Proxy › ♻️ 自动选择 › HKG G」就倒过来 |
| `upload` / `download` | 这条连接的流量（字节） |
| `start` | 建立时间 |
| `clients` | 最近十分钟内经过 fly 的程序，流量大的在前；十分钟没有流量的程序会从列表消失 |
| `clients[].connections` / `peak` | 当前连接数 / 十分钟内一次采样看到的最大连接数 |
| `clients[].traffic` | 十分钟内的流量（字节） |
| `clients[].last_seen` | 最近一次有流量的时间 |
| `clients[].hosts` | 最近访问的目标，最多三个，最新的在前 |

没有任何程序经过时，`connections` 和 `clients` 是空数组，不会是 `null`。

### `DELETE /api/connections`

断开全部活动连接（用户点「全部断开」时调用），返回 `200 {"ok":true,"closed":12}`。被断开的程序不受其它影响，它们会按自己的逻辑重连或报错。

### `DELETE /api/connections/{id}`

仅断开指定活动连接，成功返回 `{"ok":true,"closed":1}`；连接已不存在或断开失败返回 404，不会退化成断开全部。

## 环境检查

### `GET /api/doctor`

只读地检查 fly 所处的环境，每项说明看到了什么、要紧时说明怎么办。最多约 10 秒。

```json
{
  "findings": [
    { "check": "system-proxy", "level": "info", "title": "系统代理指向其它程序", "detail": "HTTP / HTTPS / SOCKS 代理：127.0.0.1:7897，不是 fly。" },
    {
      "check": "env-proxy", "level": "warning", "title": "启动环境里的代理变量指向 fly",
      "detail": "HTTPS_PROXY=http://127.0.0.1:7888",
      "advice": "在这个环境里启动的其它程序会继承它，把流量送进 fly。把变量从 shell 配置里去掉，或改成别的代理。"
    },
    {
      "check": "fake-ip", "level": "warning", "title": "节点域名被解析成了 fake-ip",
      "detail": "系统 DNS 把 hk1.example.com → 198.18.0.29。",
      "advice": "这是另一个开着 TUN 的代理工具（常见的是 Clash Verge）在接管 DNS。…"
    }
  ]
}
```

| 字段 | 说明 |
|---|---|
| `check` | 检查项：`system-proxy` 系统代理、`env-proxy` 启动环境、`fake-ip` 节点解析、`ports` 端口 |
| `level` | `ok` 正常、`info` 值得知道、`warning` 需要处理 |
| `title` | 一句话结论，可以直接展示 |
| `detail` | 看到了什么；正常时是空字符串。地址里的用户名和密码不会出现 |
| `advice` | 建议；没有时这个键缺省 |

顺序固定为系统代理、启动环境、节点解析。`ports` 只在 fly 没运行、用 `fly doctor` 命令检查时出现：守护进程占着自己的端口，网页里不会有这一项。`title`、`detail`、`advice` 都是写给用户看的中文，直接展示即可，界面按 `level` 配色。

## 版本检查

`GET /api/version/check` 复用命令行版本比较，限时 20 秒，不接收远端或路径参数；检查已配置的源码上游，可能更新 Git 的远端跟踪引用，不安装也不重启。成功返回 `up_to_date`、上游提交缩写 `latest` 和说明 `message`；无法检查时返回 503。

## 兼容接口

早期页面只认识「一份订阅」，这些接口保留并作用于当前订阅：

| 接口 | 作用 |
|---|---|
| `GET /api/subscription` | 当前订阅的 `url`、`download_proxy`、`imported`，另附 `id`、`name` |
| `POST /api/subscription` | 替换当前订阅的地址或内容（`url` / `download_proxy` / `content`），保留名称和其它设置；没有订阅时新建一份 |
| `POST /api/update` | 刷新当前订阅，异步 |

## 其它接口

| 接口 | 作用 |
|---|---|
| `GET /api/info` | 运行状态，见下表 |
| `GET /api/proxies` | 节点与分组的简化视图：类型、延迟记录、分组当前选中项和成员。订阅自带的分组也在其中，`type` 为 `Selector` / `URLTest` / `Fallback` 等；`🚀 Proxy` 的 `all` 只有节点 |
| `PUT /api/select` | 手动选择节点 `{"name":"日本 04"}`。带 `"group":"奈飞"` 时改的是订阅自己的某个分组（`/api/proxies` 里类型为 `Selector` / `URLTest` / `Fallback` 的条目），不影响 fly 的当前选择 |
| `POST /api/test` | 旧接口：同步测延迟，最多 20 秒，只返回已完成的结果 |
| `GET/POST/DELETE /api/checks` | 查询、启动、取消一次测速 / 测网站 / 浏览器分流测试 |
| `GET /api/connections`、`DELETE /api/connections` | 谁在用 fly：活动连接与十分钟内的程序；全部断开。见「连接」 |
| `GET /api/doctor` | 环境检查：系统代理、启动环境、节点解析。见「环境检查」 |
| `GET /api/rules` | 生效中的顶层规则和规则集条数 |
| `GET/PUT /api/routing` | 读取 / 整体保存「我的规则」 |
| `GET /api/rule-providers/{name}` | 分页搜索某个规则集的内容，`q` / `offset` / `limit` |

`/api/info` 的字段：

| 字段 | 说明 |
|---|---|
| `ready` | 代理端口是否已就绪 |
| `needs_subscription` | 还没有任何订阅 |
| `starting` | 启动时正在加载第一份订阅 |
| `updating` / `update_err` | 是否正在刷新，以及最近一次**替换或刷新失败**的说明 |
| `last_err` | 正在运行的配置不是刚下载的：最近一次下载失败的原因、或在用旧缓存的提醒 |
| `nodes` / `skipped` | 当前订阅的节点数 / 跳过数 |
| `current` / `auto_now` | 手动选中的节点 / 自动选择当前的节点 |
| `profile` | 正在使用的订阅 `{id, name, host, imported}`；没有订阅时缺省 |
| `adopted` | 订阅配置里被采用的内容：`dns`（是否采用了订阅的 DNS）、`groups`（采用的订阅分组数）、`ignored`（没有生效的订阅设置，例如 `tun`、`mixed-port`、`allow-lan`；没有则为空数组） |
| `subscription` | 当前订阅的流量与到期 `{used, total, expire, fetched_at}` |
| `proxy_port` / `admin_addr` | 代理端口 / 管理页地址 |
| `generation` | 配置代数，每次替换配置加一，用来丢弃过期的测试结果 |
| `version` / `commit` | 程序版本 / 构建提交 |
| `capabilities` | 当前支持的接口能力列表：profiles、connections、disconnect、doctor、version_check |
| `built_at` / `source_dir` / `uptime_seconds` | 可用构建信息、可探测源码路径、管理服务运行秒数 |
| `node_health` | 各节点最近一次自动健康检查的结果 |
| `imported` / `download_route` | 当前订阅是否本地导入 / 最近一次内容的来源（直连、备用代理、缓存、本地文件） |
| `other_clients` | 最近十分钟内经过 fly 的**非浏览器**程序名，流量大的在前，没有则空数组。用于概览页「正在使用 fly 的程序」的提示；fly 只提示，不会阻止它们 |

## 建议的轮询方式

- 每秒请求一次 `/api/info`，用它驱动「运行中 / 启动中 / 刷新中」和错误提示。
- 进入订阅页、以及任何一次订阅变更返回后，请求一次 `/api/profiles`。它要读取每份订阅的缓存，不必跟着 `/api/info` 每秒轮询。
- 提交变更前先看 `/api/info` 的 `starting` 和 `/api/profiles` 的 `updating`，直接给出提示，比收到 `409` 再解释更顺。
- 连接页打开时每 1–2 秒请求一次 `/api/connections`（后台每 100 毫秒采样一次，请求得更密只是重复拿到同一份），离开页面或标签页隐藏时停止。
- `/api/doctor` 进入诊断页时请求一次、点「重新检查」时再请求；它要读系统设置、做域名解析，不要轮询。
