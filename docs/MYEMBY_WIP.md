# MyEmby 开发快照 · 2026-12-29

这是 **未完成的开发分支**，不是发行版。基于本仓库 `main` 的 `3fc0bfb`，保留该基线对 `CLIENT_BLOCKED` 与兼容客户端开关的处理。请直接在 `wip/myemby-rex-20261229` 上接续，不要把此快照当作上游的 `main`。

## 新机器接续

```sh
git clone --branch wip/myemby-rex-20261229 https://github.com/xiangye277/MyDouyin-Emby.git
cd MyDouyin-Emby
git status -sb
```

Windows 开发时使用仓库要求的 Go 版本（本次为 Go 1.27.5，windows/amd64），从仓库根目录执行：

```powershell
go test ./internal/app ./internal/plugin ./internal/core -run '^Test(.*Emby|Rex|HubLocal|HubWatchlist|Watchlist|LocalPlaySession|PluginDongpianHubSearchResumeSplitCompanionCLIAndEnglishUI|Plugin.*Danmaku)' -count=1
go vet ./internal/app ./internal/plugin ./internal/core
go build -o build.noindex/windows/MyDouyin-MyEmby.exe .
```

内置 Emby 插件版本为 `0.1.7`。若新机器上已有旧插件，先在「我的」检查版本；确认要更新且已备份自定义改动后，可运行 `./build.noindex/windows/MyDouyin-MyEmby.exe plugin install internal/plugin/builtin/emby`。

## 从哪里继续

- 桌面：`internal/app/plugin_emby_rex*.go` 是各页及测试；`plugin_ui.go`、`plugin_state.go`、`plugin_player.go` 负责宿主路由、返回栈与播放。测试夹具要用真实路由 ID `emby`，`emby_test` 走通用界面。主要验证多季续播、全屏／窄窗、音轨字幕切换、跨账号收藏、本地导入与播放。
- 插件和核心：`internal/plugin/builtin/emby/`、`internal/plugin/clone.go`、`internal/core/hub_*.go`。推荐与详情评分依赖可选网关；无数据不补造平台。资源库需要另行配置授权网关和主密钥。离线缓存页目前只统计和清理本插件封面。
- 移动端：一并保存了 `ios/MyDouyin/` 和 `tv/android/` 下已有的开发草稿。Android 可在 `tv/android` 运行 `./gradlew :app:testDebugUnitTest --tests '*PhoneBrowseUiTest*'`。iOS 需在装有 Xcode 的 Mac 上另验。
- 这不是全仓测试全绿或真实设备验收的标记。此前短测试在英文倍速提示、通用 seek、B 站 CDN、WebDAV 和伴侣服务上有失败。提交前后的模拟测试不替代实际服务器、视频解码和人工验收。

## 不在 Git 中的内容

个人 Emby 连接、密钥、缓存、离线媒体、原始交接压缩包、参考素材与单独维护的网关不在此分支。普通构建和上述模拟测试不需要真实账号。若要重新导出离屏 PNG，需另备参考素材，设置 `MYEMBY_REFERENCE_ART` 指向包含 `showcase-*.jpg` 的目录，`MYEMBY_RENDER_DIR` 指向独立输出目录（均为绝对路径），然后运行 `go test ./internal/app -run '^TestEmbyRexRenderedPages$' -count=1`。真实配置只通过本机设置或环境变量提供，不要提交到仓库。
