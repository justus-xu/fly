# fly 管理页接口对接

新版六页已经接入开发分支实际 Go 接口。完整契约以 [docs/API.md](../docs/API.md) 为准。

- 通过 `/api/info` 的 `capabilities` 决定可用入口：profiles、connections、disconnect、doctor、version_check；旧服务仍保留单订阅和兼容降级。
- 连接管理使用实际 `active/upload_total/download_total/connections/clients`，总数不等于最多 300 条返回记录。节点链从目标分组向出口展示；十分钟内程序的流量来自后端窗口统计，不当作累计流量。断开单条和全部均需 UI 确认。
- 诊断调用 `GET /api/doctor`，按后端 `level/title/detail/advice` 渲染。版本检查只比较配置的 Git 上游，不更新或重启。
- 订阅配置采用信息来自 `info.adopted`；没有返回数据时标为未知。多订阅增删切和编辑保留事务失败回退。
- 节点页支持后端返回的独立订阅分组；`PUT /api/select` 传入 `group` 时不会修改 fly 主选择。

## 验收命令

```sh
cd web
npm test
npm run typecheck
npm run build
cd ..
go test -race ./...
go vet ./...
python3 scripts/acceptance/clean_room.py --binary ./fly --install
node web/scripts/verify-export.mjs
```

先构建真实 Go 二进制再执行隔离验收；最后一个命令比较已提交的嵌入资源。测试连接只使用隔离实例。

`node web/scripts/preview.mjs 7899` 启动安全演示 API，不读取个人配置或订阅。用该服务拍摄新版截图；真实协议转发由 clean-room 单独验证。旧版本预览参数仍支持 `--legacy`、`--profiles-only` 与 `--fresh`。界面标注演示数据，截图不代表用户实际网络或节点。
