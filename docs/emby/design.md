# MyEmby：MyDouyin 里的 Emby 模式

## 1. 调研：能用哪些开源 Emby 项目

| 项目 | 语言/形态 | 许可 | 能复用什么 | 结论 |
|---|---|---|---|---|
| [qEmby](https://github.com/AlanHJ/qEmby) | Qt6/C++20 桌面客户端 | MIT | 功能面基准：首页轮播、音乐专辑、直播频道、进度条悬停预览、多段续播、HLS、播放列表、下载、元数据编辑 | 只借功能清单，不借代码（C++/Qt 与 MyGo 不兼容） |
| [plezy](https://github.com/edde746/plezy) | Flutter 多端 | MIT | 交互基准：库/合集/播放列表、跨端布局 | 只借交互 |
| [jellypilot](https://github.com/hewel/jellypilot) | Rust + 内嵌 mpv | MIT | 结论验证：原生解码、不做强制转码的可行性 | 只借结论 |
| [EmbyX](https://github.com/juneix/EmbyX) | Web/PWA | MIT | 「像刷抖音一样刷 Emby」的信息流形态 | 与本项目调性一致，列为后续「刷片」入口 |
| remby / emby-go / jellyfin-go | Go 客户端（多为生成代码） | MIT/MPL/Apache | 接口签名与端点覆盖 | 代码量与类型体系不适合嵌进本仓库：MyDouyin 的 API 层只用扁平的、可直接映射到 UI 的结构体，因此自写薄客户端，用官方 REST 文档核对 |

**复用策略**：不引入外部 Go 客户端依赖（生成代码上万行、类型体系与 MyGo UI 不匹配、且会破坏本仓库「少依赖、纯 Go」的约束）。以官方 [Emby REST API](https://dev.emby.media/reference/RestAPI/) 为准，自写 `internal/emby`；功能面以 qEmby / plezy / EmbyX 为验收基准。

## 2. 架构

```
internal/emby         纯 Go 客户端（无 UI 依赖）
  emby.go             登录、Views、Items、详情、季/集、PlaybackInfo、进度上报、已看/收藏、图片
  extras.go           局域网发现、快速连接、演员、相似、接下来、类型、播放列表、多片源、画质档位、字幕地址
internal/app
  emby_state.go       模式状态：根页面、分页列表、详情、登录/登出、进度检查点、错误本地化
  emby_ui.go          界面：Dock、顶栏、首页书架、媒体库与筛选、详情（主演/相似/选集）、搜索、收藏、服务器页
  emby_player.go      播放器：直连/转码、画质、音轨、字幕、进度、下一集、连播
```

与其它模式一致：`appMode` 增加 `modeEmby`，走 `switchMode` / `enterMode` / `suspendMode`，Ctrl/Cmd+9 进入，设置里保存服务器与会话。

## 3. 功能矩阵（验收清单）

| 能力 | 状态 | 说明 |
|---|---|---|
| 手动填服务器地址 | 完成 | `http://ip:8096`，缺协议自动补 |
| 局域网自动发现 | 完成 | UDP 7359 广播 `who is EmbyServer?`，多网卡广播地址 |
| 用户名密码登录 | 完成 | `/Users/AuthenticateByName`，token 持久化 |
| 快速连接（Quick Connect） | 完成 | 取码 → 轮询 → `AuthenticateWithQuickConnect` |
| 自签名 HTTPS | 完成 | 可选忽略证书校验 |
| 退出登录 / 换服务器 | 完成 | 清 token，回到服务器页并重新发现 |
| 首页继续观看 | 完成 | `Filters=IsResumed` |
| 首页接下来 | 完成 | `/Shows/NextUp` |
| 首页最新添加 | 完成 | `/Users/{id}/Items` 按 `DateCreated` 倒序（此服务器 `/Items/Latest` 缺 ParentId 会 500） |
| 首页收藏 | 完成 | `Filters=IsFavorite` |
| 媒体库列表 | 完成 | `/Users/{id}/Views`，按库类型给图标 |
| 媒体库分页 | 完成 | 每页 30，滚动到底自动加载 |
| 合集（BoxSet）浏览 | 完成 | boxsets 库按合集列出；合集详情列子项，可「播放全部」并连播 |
| 排序 | 完成 | 名称 / 最近添加 / 评分 / 年份 |
| 类型筛选 | 完成 | 优先 `/Genres`；服务器返回空时从已加载条目派生 |
| 观看状态筛选 | 完成 | 全部 / 未看 / 已看 / 收藏 |
| 搜索 | 完成 | 全库搜索，按电影/剧集/单集过滤 |
| 详情：简介、评分、年份、分级 | 完成 | `Fields` 拉全 |
| 详情：主演 | 完成 | `People`，含头像与角色 |
| 详情：相似推荐 | 完成 | `/Items/{id}/Similar` |
| 详情：季与选集 | 完成 | `/Shows/{id}/Seasons|Episodes` |
| 播放：直连 | 完成 | `DirectStreamUrl` / `/Videos/{id}/stream?static=true`，交给 `internal/media` 原生解码与 remux |
| 播放：转码 | 完成 | 画质档位 → `MaxStreamingBitrate` → `TranscodingUrl`（HLS） |
| 播放：音轨切换 | 完成 | `AudioStreamIndex`，保位重开 |
| 播放：字幕 | 完成 | 文本轨本地渲染（服务器给文件就用服务器，否则从 MKV 容器实时读取）；只有图形轨（PGS/VBox）交服务端烧录 |
| 播放：进度上报 | 完成 | `Sessions/Playing`、`/Progress`、`/Stopped`，10 秒一次 |
| 断点续播 | 完成 | 进入详情/播放取 `PlaybackPositionTicks`；离开模式再进接着播 |
| 下一集 / 连播 | 完成 | 集列表内自动续播，尊重「自动连播」设置 |
| 收藏 / 标记已看 | 完成 | 详情页与播放页，状态回写到列表、书架与播放器 |
| 播放倍速、音量、网页全屏、全屏 | 完成 | 栏上各有控件；倍速按模式独立记忆 |
| 播放器快捷键 | 完成 | 空格播放/暂停，←→ 快退快进，H/Y 等走全局按键表（`modeEmby` 已接入 `seekBy`/`playerKeys`/`playPause`） |
| 字幕设置 | 完成 | 开关、字号、样式（描边/半透明底/无）、位置（靠下/居中/较高）、时间偏移（±0.5 秒）、重置；六个播放器共用 |
| 弹幕 | 完成 | danmu_api 多源匹配、时间偏移、字号/透明度/区域/速度/样式、合并重复、屏蔽词 |
| 控制栏 | 完成 | 指针静止 2.5 秒淡出并隐藏光标，暂停/拖动/菜单开时钉住；一行三组，按窗口宽度逐级取舍 |
| 线路切换 | 完成 | 同一文件的多条线路折叠；失败自动换线，栏上「线路 N/M」 |
| 画质优先 | 完成 | 默认开：播放原片不设码率上限；手动降档视为明确要转码 |
| 搜索历史与联想 | 未包含 | 搜索为回车触发；Emby 没有热词接口，历史留待本地记录 |
| 播放列表 | 未包含 | 客户端端点已删除（避免死代码）；合集已覆盖同类场景 |
| 音乐、照片、直播电视 | 未包含 | 需要独立的音频/图片/直播播放器，属于下一阶段；本模式定位是「电影/剧集视频客户端」 |


## 3.1 模块融合（Rex 公开订阅）

`internal/rex` 把 Rex 的四个脚本所依赖的公开数据读进来，按它们自己的模块契约组织；`internal/app/emby_discover.go` 是 发现 页，把模块条目落回 Emby 库。

**模块契约（照 WidgetMetadata 归纳，Go 版）**

| 字段 | 含义 |
|---|---|
| `ID` / `Title` / `Subtitle` | 模块的身份与文案 |
| `Param` | 可选参数（`enumeration` 的下拉/分段），如 星期、放送形式 |
| `Cache` | **模块自己声明的**缓存时长（30 分钟 ~ 1 小时），与 `cacheDuration` 对位；内核不写死 |
| `load` | 返回统一形状 `[]rex.Item` |

**统一条目形状**：`ID`(TMDB)、`Title`、`OriginalTitle`、`ReleaseDate`、`PosterPath`/`BackdropPath`（路径而非 URL，图片由客户端按 TMDB 图床拼 w342/w780）、`Rating`、`MediaType`、`Genres`、`Rank`。

**已融合的 5 个模块**（数据源 `assets.rexnow.tv`，实测 200）：

| 模块 | 参数 | 数据 |
|---|---|---|
| 每日播出 | 今天 / 星期一…星期日 | `latest.json`，缺失时按日期往前回退 7 天归档；全缺也返回空而不报错 |
| 近期注目 | — | `latest_bangumi_trending.json` |
| 排行榜 | — | `latest_bangumi_rank.json`（带 `bangumi_rank`） |
| 年度新番 | — | `latest_bangumi_seasonal.json` |
| 分类 | TV / 网络 / 电影 / OVA | `latest_bangumi_cat_{cat}.json` |

**落回库的方式**：点模块条目 → 用标题在 Emby 里搜 `Movie,Series` → 标题归一化（去标点/空格/年份后缀）相同则打开详情；没有匹配就把搜索页打开并提示「库里没有《X》」。**模块只负责发现，能不能播由服务器决定**，不假装。

**明确未包含**（不半成品）：
- `rex-tmdb.js` 的 12 个模块：需要 TMDB 的 `Widget.tmdb` 代理与 API key，本机没有；接入要先有令牌与限流策略。
- `nlsearch.js` 的 AI 发现：需要 AI 网关与 userID 限流，属于另一套凭据。
- `danmu.js` 的 Rex 弹幕协议：我们已有 `internal/danmu`（danmu_api 的 `/match` + `/comment`），两套协议不同，不并。

## 4. 三级审查员机制

每个阶段设三级审查，低→中→高依次过，任一级不通过则回退修改后重审。

### 低级审查员（L1，实现规范）
- 编译与 `go vet` 零告警
- `gofmt` 一致、命名与本仓库风格一致（`emby` 前缀、无缩写歧义）
- 所有用户可见文案走 `tl()`，`enText` 有对应英文（`TestEnglishHasEveryString`、`TestShownTextGoesThroughTl`）
- 无死代码、无未使用字段、无 `TODO`
- 新代码没有绕过既有抽象（图片缓存、播放器、分页列表）

### 中级审查员（L2，协议与健壮性）
- 每个 Emby 端点的方法/参数/返回字段与官方文档一致
- token 在头与查询串都带上（部分部署只认其一）
- 并发：所有网络回调回到 `a.post`，gen 计数丢弃过期结果
- 错误：超时、401、404、空片源、播放器打开失败都有可见提示与重试
- 边界：空库、单集剧、无海报、无字幕、超长剧集、断网重连
- 资源：`release()` 关流、取消 context、不泄漏 goroutine

### 高级审查员（L3，产品与架构）
- 功能矩阵无缺项（对照 qEmby/plezy 基准）
- 交互与其它模式一致：Dock、顶栏、返回、Esc、剧场、快捷键
- 状态机自洽：登录/登出、库切换、筛选重载、播放页返回
- 架构：UI 不直接发 HTTP；状态只在 `emby_state.go` 改；播放器只管播放
- 测试：客户端有 httptest 覆盖，审查记录留档

审查记录见 [review.md](review.md)。
