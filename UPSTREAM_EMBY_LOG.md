# MyEmby 上游自动记录

> 本文件由 `.github/scripts/update_emby_records.mjs` 自动生成，请勿手工编辑；人工整理的说明、完整索引与维护记录见 [EMBY_CHANGELOG.md](EMBY_CHANGELOG.md)。
> 上游仓库：[margbug01/MyDouyin](https://github.com/margbug01/MyDouyin)；数据基于上游 `main` 提交 [`fb5b1c06`](https://github.com/margbug01/MyDouyin/commit/fb5b1c0695d5b051df839b227dd9b09c5a7b5b7e)（2026-12-28），插件目录 `internal/plugin/builtin/emby/`。

## 当前状态

| 项目 | 值 |
| --- | --- |
| 上游 `main` | [`fb5b1c06`](https://github.com/margbug01/MyDouyin/commit/fb5b1c0695d5b051df839b227dd9b09c5a7b5b7e) |
| 上游 `main` 提交时间（UTC） | 2026-12-28T14:16:22Z |
| 上游 `main` 最新提交 | fix(douyin): tell Douyin only what was watched, once a play (#1713) |
| 当前插件版本 | `0.1.6` |
| 插件目录 | `internal/plugin/builtin/emby/` |

## 一、插件版本历史（自动）

| 插件版本 | 日期（UTC） | 上游提交 | 内容 | 关联引用 |
| --- | --- | --- | --- | --- |
| `0.1.0` | 2026-12-21 | [`c96ab17a`](https://github.com/margbug01/MyDouyin/commit/c96ab17a5e105ca4175d3b6cbfc3c17f0d534cff) | feat(plugin,emby): add Emby plugin host upgrades and built-in MyEmby plugin across all platforms (#1002) | [#1002](https://github.com/margbug01/MyDouyin/issues/1002) |
| `0.1.1` | 2026-12-22 | [`01bae8f1`](https://github.com/margbug01/MyDouyin/commit/01bae8f1c4e5bd80c73d4f025955f6b14182fd29) | fix(emby): use /Videos path for direct-play and HLS stream URLs (#1356) | [#1356](https://github.com/margbug01/MyDouyin/issues/1356) |
| `0.1.2` | 2026-12-22 | [`b1406c28`](https://github.com/margbug01/MyDouyin/commit/b1406c281e32f0a4b71801ee7208d7f2ade56b40) | feat(emby): name every episode 第1季 第1集 事故 (#1351) | [#1351](https://github.com/margbug01/MyDouyin/issues/1351) |
| `0.1.3` | 2026-12-24 | [`164601d3`](https://github.com/margbug01/MyDouyin/commit/164601d30e72135c8c744d5e3a800e494f551aec) | fix(emby): resume a transcoded line without two readers fighting over it (#1441) | [#1441](https://github.com/margbug01/MyDouyin/issues/1441) |
| `0.1.4` | 2026-12-24 | [`fbef0cf6`](https://github.com/margbug01/MyDouyin/commit/fbef0cf6e92af91f774e3fb178ff9c421d497133) | fix(emby,jellyfin): keep saved passwords to their server, and make 720p 720p | — |
| `0.1.5` | 2026-12-25 | [`b40c6026`](https://github.com/margbug01/MyDouyin/commit/b40c60262ebb13c74ad2ebc416b9589e72c9bc69) | assets(plugin): unify porcelain icons, strip opaque corners, and add icon gates | — |
| `0.1.6` | 2026-12-28 | [`ddc5a5f3`](https://github.com/margbug01/MyDouyin/commit/ddc5a5f34c5f7f29248028139b6bb62ca22e11e8) | fix(emby): 新增默认关闭的「兼容客户端名」开关 (#1641) | [#1641](https://github.com/margbug01/MyDouyin/issues/1641) |

## 二、上游主线提交（修改插件目录，自动）

共 13 个提交。

| 日期（UTC） | 提交 | 作者 | 提交后版本 | 摘要 | 关联引用 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-21 | [`c96ab17a`](https://github.com/margbug01/MyDouyin/commit/c96ab17a5e105ca4175d3b6cbfc3c17f0d534cff) | marg | `0.1.0` | feat(plugin,emby): add Emby plugin host upgrades and built-in MyEmby plugin across all platforms (#1002) | [#1002](https://github.com/margbug01/MyDouyin/issues/1002) |
| 2026-12-22 | [`01bae8f1`](https://github.com/margbug01/MyDouyin/commit/01bae8f1c4e5bd80c73d4f025955f6b14182fd29) | xiangye277 | `0.1.1` | fix(emby): use /Videos path for direct-play and HLS stream URLs (#1356) | [#1356](https://github.com/margbug01/MyDouyin/issues/1356) |
| 2026-12-22 | [`7f2e2dc4`](https://github.com/margbug01/MyDouyin/commit/7f2e2dc47852800301f9af03884847c68a0d4bb4) | xiangye277 | `0.1.1` | fix(emby): list all series episodes when opening an episode card (#1358) | [#1358](https://github.com/margbug01/MyDouyin/issues/1358) |
| 2026-12-22 | [`529e90ff`](https://github.com/margbug01/MyDouyin/commit/529e90ff9efe8b5a14cd3f5be7cf7c7c1c56e84f) | marg | `0.1.1` | fix(emby): start an episode card at its own episode | [#1358](https://github.com/margbug01/MyDouyin/issues/1358) |
| 2026-12-22 | [`4698ac42`](https://github.com/margbug01/MyDouyin/commit/4698ac42a62f3eb4e1803e19a041647abbc43008) | marg | `0.1.1` | fix(plugin): play Emby streams that a CDN serves | [#1362](https://github.com/margbug01/MyDouyin/issues/1362) |
| 2026-12-22 | [`b1406c28`](https://github.com/margbug01/MyDouyin/commit/b1406c281e32f0a4b71801ee7208d7f2ade56b40) | marg | `0.1.2` | feat(emby): name every episode 第1季 第1集 事故 (#1351) | [#1351](https://github.com/margbug01/MyDouyin/issues/1351) |
| 2026-12-22 | [`dfb61d63`](https://github.com/margbug01/MyDouyin/commit/dfb61d636309e5345d01059f90c77397b5571bf2) | marg | `0.1.2` | feat(emby): say 电视剧, 动漫, 纪录片 and so on for each work (#1352) | [#1352](https://github.com/margbug01/MyDouyin/issues/1352) |
| 2026-12-22 | [`5136a0f1`](https://github.com/margbug01/MyDouyin/commit/5136a0f1f9d04ae16fd69b76cc24303915b74dc9) | marg | `0.1.2` | feat(emby): name a line by its specs, not its file (#1353) | [#1353](https://github.com/margbug01/MyDouyin/issues/1353) |
| 2026-12-22 | [`19369593`](https://github.com/margbug01/MyDouyin/commit/19369593ebf46245e47543b426ebe4aa298cf6f5) | marg | `0.1.2` | feat(media): show an MKV's PGS picture subtitles (#1355) | [#1355](https://github.com/margbug01/MyDouyin/issues/1355) |
| 2026-12-24 | [`164601d3`](https://github.com/margbug01/MyDouyin/commit/164601d30e72135c8c744d5e3a800e494f551aec) | marg | `0.1.3` | fix(emby): resume a transcoded line without two readers fighting over it (#1441) | [#1441](https://github.com/margbug01/MyDouyin/issues/1441) |
| 2026-12-24 | [`fbef0cf6`](https://github.com/margbug01/MyDouyin/commit/fbef0cf6e92af91f774e3fb178ff9c421d497133) | marg | `0.1.4` | fix(emby,jellyfin): keep saved passwords to their server, and make 720p 720p | — |
| 2026-12-25 | [`b40c6026`](https://github.com/margbug01/MyDouyin/commit/b40c60262ebb13c74ad2ebc416b9589e72c9bc69) | marg | `0.1.5` | assets(plugin): unify porcelain icons, strip opaque corners, and add icon gates | — |
| 2026-12-28 | [`ddc5a5f3`](https://github.com/margbug01/MyDouyin/commit/ddc5a5f34c5f7f29248028139b6bb62ca22e11e8) | marg | `0.1.6` | fix(emby): 新增默认关闭的「兼容客户端名」开关 (#1641) | [#1641](https://github.com/margbug01/MyDouyin/issues/1641) |

## 三、插件目录外的 Emby 关键词命中提交（自动）

以下为上游 `main` 中提交信息包含 `emby`（忽略大小写）、但未修改 `internal/plugin/builtin/emby/` 的提交；可能包含直接相关或间接提及，供人工核对。

| 日期（UTC） | 提交 | 作者 | 涉及文件 | 摘要 | 关联引用 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-21 | [`7254eba1`](https://github.com/margbug01/MyDouyin/commit/7254eba1fd2d9f97944b9a72511d66a595fab9ba) | marg | `internal/app/plugin_dev_reload.go`, `internal/app/plugin_emby_desktop_test.go`, `internal/app/plugin_manage.go`, `internal/app/plugin_player.go` … | Merge main (Emby plugin system #1002) into swarm-integrated-20261222 | [#1002](https://github.com/margbug01/MyDouyin/issues/1002) |
| 2026-12-21 | [`cdf4a3a2`](https://github.com/margbug01/MyDouyin/commit/cdf4a3a29336f38857092d3b4e352f42bfe5ec73) | marg | `ios/MyDouyin/Features/Settings/PluginSettingsViewController.swift`, `ios/MyDouyinTests/CoreContractTests.swift` | fix(ios,emby): guard UIButton.Configuration.indicator for iOS 15.0 deployment target | — |
| 2026-12-22 | [`beb8922a`](https://github.com/margbug01/MyDouyin/commit/beb8922a17efa0d77417971d8ec9529a722ec7ca) | marg | `internal/app/plugin_emby_desktop_test.go`, `internal/app/plugin_player.go`, `internal/core/mode_emby_core_test.go`, `internal/core/mode_plugin.go` … | Merge MyEmby playback: /Videos paths, whole series, CDN streams (#1356 #1358 #1362) | [#1356](https://github.com/margbug01/MyDouyin/issues/1356) [#1358](https://github.com/margbug01/MyDouyin/issues/1358) [#1362](https://github.com/margbug01/MyDouyin/issues/1362) |
| 2026-12-22 | [`b0bffc73`](https://github.com/margbug01/MyDouyin/commit/b0bffc73068b55add6979a381c92960412d38de8) | marg | `internal/core/incognito_1151_test.go`, `internal/core/server.go`, `tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/AppViewModel.kt`, `tv/android/app/src/test/java/dev/margbug/mydouyin/tv/ui/Incognito1151Test.kt` | fix(incognito): hide the watch history MyTV and the sites keep themselves (#1151) | [#1151](https://github.com/margbug01/MyDouyin/issues/1151) |
| 2026-12-22 | [`01363898`](https://github.com/margbug01/MyDouyin/commit/013638987d8b97865fba5b352b2d02c51088dc92) | xiangye277 | `internal/app/plugin_player.go`, `internal/app/plugin_subtitle_fallback_test.go`, `internal/app/plugin_tracks.go` | fix(emby): honor default subtitle language and fall back to embedded tracks (#1363) | [#1363](https://github.com/margbug01/MyDouyin/issues/1363) |
| 2026-12-22 | [`7ede8db4`](https://github.com/margbug01/MyDouyin/commit/7ede8db40d78fdf058bb3b6ec382fc3a581b4115) | marg | `internal/app/plugin_player.go`, `internal/app/plugin_subtitle_fallback_test.go`, `internal/app/plugin_tracks.go` | fix(emby): match the fallback subtitle's language and keep the user's pick (#1363) | [#1363](https://github.com/margbug01/MyDouyin/issues/1363) [#1355](https://github.com/margbug01/MyDouyin/issues/1355) |
| 2026-12-24 | [`286cac04`](https://github.com/margbug01/MyDouyin/commit/286cac047aaed31f030a8079b818887156a0b454) | marg | `PROGRESS.md`, `internal/media/proxy.go`, `internal/media/proxy_static_1441_test.go`, `internal/media/resume_1441_test.go` | fix(media): bound Emby Static probes and stream large player ranges in windows (#1441) | [#1441](https://github.com/margbug01/MyDouyin/issues/1441) |
| 2026-12-25 | [`52f61462`](https://github.com/margbug01/MyDouyin/commit/52f61462d644a3a7fa529394e8659ec694a823b6) | marg | `internal/app/i18n_en_settings.go`, `internal/app/picture_cadence.go`, `internal/app/plugin_player.go`, `internal/app/plugin_soft_decode_1441_test.go` … | feat(windows): plugin videos can decode on the CPU, and the diag log shows picture cadence (#1441) | [#1441](https://github.com/margbug01/MyDouyin/issues/1441) |

## 四、上游 Emby 相关 PR / issue（GitHub 搜索自动）

搜索条件：`repo:margbug01/MyDouyin emby`，按更新时间排序；命中可能包含间接相关项，请以链接内容与人工索引为准。

| 编号 | 类型 | 状态 | 作者 | 标题 | 最近更新 |
| --- | --- | --- | --- | --- | --- |
| [#1745](https://github.com/margbug01/MyDouyin/issues/1745) | Issue | open | l1316029358-cmyk | Android TV 版跳过片头片尾没有时长设置入口，懂片帝源也不生效 | 2026-12-28 |
| [#1641](https://github.com/margbug01/MyDouyin/pull/1641) | PR | closed | xiangye277 | fix(emby): 兼容 CLIENT_BLOCKED 服务器回退到允许的客户端名 | 2026-12-28 |
| [#1603](https://github.com/margbug01/MyDouyin/issues/1603) | Issue | closed | jinmeng3 | 无痕模式建议可以针对不同平台指定设置 目前只能统一设置 | 2026-12-26 |
| [#1561](https://github.com/margbug01/MyDouyin/issues/1561) | Issue | closed | richardtoby | 红果短剧接近集尾时整机假死、只能断电（AMD Vega 8 核显，0.3.34 引入） | 2026-12-25 |
| [#1546](https://github.com/margbug01/MyDouyin/issues/1546) | Issue | open | azui010 | [bug]TV版 myDouyin模式，抖音短视频偏好分辨率被动降低为低画质 | 2026-12-28 |
| [#1543](https://github.com/margbug01/MyDouyin/issues/1543) | Issue | closed | JokerAB | 桌面端Mybili的App推荐是使用已登录账号的App推荐数据吗 | 2026-12-25 |
| [#1525](https://github.com/margbug01/MyDouyin/issues/1525) | Issue | closed | 1030392542 | 抖音私信 | 2026-12-25 |
| [#1509](https://github.com/margbug01/MyDouyin/issues/1509) | Issue | closed | nightraide | ios端希望都能登录账号 | 2026-12-26 |
| [#1441](https://github.com/margbug01/MyDouyin/issues/1441) | Issue | open | shineben | [Bug] MyTV/Emby 内置播放器播放 HEVC 10-bit 长视频卡死：本地桥接发出近 1GB Range，续播点停滞 20s 无画面（外部播放器正常） | 2026-12-28 |
| [#1405](https://github.com/margbug01/MyDouyin/issues/1405) | Issue | open | margbug01 | [汇总] 插件市场新平台 / 新插件提案（长期置顶） | 2026-12-28 |
| [#1371](https://github.com/margbug01/MyDouyin/issues/1371) | Issue | closed | mildthirteen-art | [功能建议] 补齐 NAS 伴侣对插件配置（Emby/漫源等）的 WebUI 管理，并支持桌面端向伴侣推送/双向同步 | 2026-12-24 |
| [#1370](https://github.com/margbug01/MyDouyin/pull/1370) | PR | merged (2026-12-23) | smysle | fix(media): remux MKV integer PCM tracks to lossless verbatim FLAC in fMP4 | 2026-12-23 |
| [#1364](https://github.com/margbug01/MyDouyin/issues/1364) | Issue | closed | mill3r999 | [功能建议] 「快速打开分区 / 模式」快捷键扩展支持所有已安装插件及全部分区（不仅限于 10 个内置模式） | 2026-12-22 |
| [#1363](https://github.com/margbug01/MyDouyin/pull/1363) | PR | closed | chnanan007 | fix(app): honor default subtitle language and fall back to embedded subtitles | 2026-12-22 |
| [#1362](https://github.com/margbug01/MyDouyin/pull/1362) | PR | closed | chnanan007 | fix(emby): authorize CDN stream origins during playback | 2026-12-22 |
| [#1358](https://github.com/margbug01/MyDouyin/pull/1358) | PR | closed | xiangye277 | fix(emby): list all series episodes when opening an episode card | 2026-12-22 |
| [#1356](https://github.com/margbug01/MyDouyin/pull/1356) | PR | closed | xiangye277 | fix(emby): use /Videos path for direct-play and HLS stream URLs | 2026-12-22 |
| [#1355](https://github.com/margbug01/MyDouyin/issues/1355) | Issue | closed | xiangye277 | [问题反馈] MyEmby 播放《漫长的季节》没有字幕：只有 PGS 图形字幕，Emby 字幕接口返回空 | 2026-12-22 |
| [#1354](https://github.com/margbug01/MyDouyin/issues/1354) | Issue | closed | xiangye277 | [问题反馈] MyEmby 播放《漫长的季节》所有线路都失败：MKV 音轨为 PCM，内置播放器不支持 | 2026-12-23 |
| [#1353](https://github.com/margbug01/MyDouyin/issues/1353) | Issue | closed | xiangye277 | [功能建议] Emby 播放线路标签显示简洁剧目规格 | 2026-12-22 |
| [#1352](https://github.com/margbug01/MyDouyin/issues/1352) | Issue | closed | xiangye277 | [功能建议] Emby 卡片按剧目类型显示 电视剧/电影/动漫/纪录片/综艺 | 2026-12-22 |
| [#1351](https://github.com/margbug01/MyDouyin/issues/1351) | Issue | closed | xiangye277 | [功能建议] Emby 剧集集数显示统一为「第N季 第M集 / 第M集」 | 2026-12-22 |
| [#1336](https://github.com/margbug01/MyDouyin/issues/1336) | Issue | closed | mill3r999 | [功能建议] 插件市场新增「Plex」插件（零风控直连用户自建媒体库播放影视剧） | 2026-12-23 |
| [#1323](https://github.com/margbug01/MyDouyin/issues/1323) | Issue | closed | Deskfrest | docker无头伴侣里缺失twitter账号/cookie同步的功能 | 2026-12-22 |
| [#1287](https://github.com/margbug01/MyDouyin/issues/1287) | Issue | closed | mill3r999 | [功能建议] 插件市场新增 Jellyfin 插件（零风控直连用户自建开源媒体库） | 2026-12-23 |
| [#1151](https://github.com/margbug01/MyDouyin/issues/1151) | Issue | closed | ge6bu6 | 增加功能：让人选择可以一键关闭历史观看记录 | 2026-12-20 |
| [#1002](https://github.com/margbug01/MyDouyin/issues/1002) | Issue | closed | xiangye277 | [功能建议] 插件市场增加 Emby 插件：连接用户自己的 Emby 服务器播放影视剧 | 2026-12-21 |
| [#794](https://github.com/margbug01/MyDouyin/issues/794) | Issue | closed | Allanliu1999 | MyCCTV（v0.1.0）播放时视频花屏 | 2026-12-15 |
| [#473](https://github.com/margbug01/MyDouyin/issues/473) | Issue | closed | Allanliu1999 | 下载功能强化：支持单个剧视频，整剧封面/单季封面，字幕/弹幕下载 | 2026-12-10 |
| [#458](https://github.com/margbug01/MyDouyin/issues/458) | Issue | closed | 420110577 | 新增功能：本地影音播放 | 2026-12-11 |

## 五、上游 CHANGELOG 中的 Emby 关键词命中（自动）

按上游 `CHANGELOG.md` 的 `##` 版本段落聚合；一条发布说明可能同时包含多个主题。

| 上游版本段落 | 命中内容 |
| --- | --- |
| `0.3.42` | - **Windows 听书免 PowerShell、MKV 音轨兼容与抖音 / B 站 / 红果 / 漫画修复** Windows 番茄系统离线听书改为进程内原生 SAPI 5 COM 直接合成到内存流，彻底移除隐藏 Base64 PowerShell 子进程与临时文件，避免触发安全软件误杀及主程序卡死（#1729）。Windows 11（24H2+）缺失系统杜比解码器时，MKV 不再整片报 `0xc00d5212`，改为自动选用下一条可播音轨或在仅剩不可解音轨时明确提示外部播放器（#1703）。抖音原声入口移至作者名行右侧不再单独占行挡字幕（#17… |
| `mobile-0.4.21` | - **Android 内置多格式音频软解、封面加载修复与 SideStore 源（Android & iOS）** Android 与 TV 新增内置 LGPL 版 FFmpeg 8.1.4 音频解码器，在系统解码器之后兜底软解 MKV 等片源的 AC-3、E-AC-3、DTS、TrueHD、FLAC 音轨并折算立体声，解决老盒子播 1080P MKV 有画无声，诊断信息新增「音轨」一行；iOS 遇到不支持的音轨时改为明确说明声音格式（#1703）。修复部分 Android 14 TV 因系统离线误判或磁盘缓存只读导致全站封面空白的问题，并在「设置 … |
| `0.3.37` | - **新增官方 Jellyfin 与 Reddit 插件、知乎与 X（推特）Liquid Glass 焕新** 新增官方 **Jellyfin（MyJellyfin）** 与 **Reddit** 插件（支持 Liquid Glass 时间线视图），修复 Emby / Jellyfin 多服务器密码隔离与 720P 档位匹配。**知乎**升级 Liquid Glass 面板与底栏、去除重复推荐并支持原地展开回复；**X（推特）**按 x.com 样式展示回复、新增 Liquid Glass 紧凑双栏展开与悬浮栏滚轮透传，修复访客主页与图片加载及译文位… |
| `0.3.36` | - **Windows 退出稳定、播放代理修复与内存释放** 退出时跳过第三方 DLL 清理避免异常弹窗（#959）；老旧 Intel 核显驱动限制单 Media Engine 播放避免红果卡死（#1442）；本地媒体代理收到首字节后再提交 `206` 并释放快进遗留连接，修复 TVBox 网盘连续快进空 206 卡死（#1492）；Emby Static 直连起播预读收紧为 256 KiB、大跨度 Range 按 4 MiB 分窗回源，解决长视频挂起卡顿（#1441）；释放离屏弹幕画布与闲置隐藏网页内存。 |
| `0.3.35` | - **Windows 播放更稳：显存释放、2K/4K 预取、长播自动换址与重影修复** 关闭视频后会自动释放 Windows 解码器显存缓冲，久刷不再内存一路上涨。拆轨代理在当前分块读完前提前预取下一块并扩大单边未读缓存，解决 2K/4K 高码率画面周期停顿与重复下载（#1059 #1272）。修复 Emby 转码线路续播时音画双读拉扯单个 ffmpeg 导致的 404 卡死（#1441）；B 站 4K 长播中途遇旧地址 403 或限速会自动重取新地址续播（#1427）；懂片帝等插件播到一半断流会自动重新解析当前线路保进度接上（#1434）。红果 S… |
| `0.3.33` | - **MyEmby `v0.1.2`：图形字幕、清楚的集数和线路** 直连播放 MKV 时支持内封的 PGS 图形字幕，会按默认字幕语言自动选上（#1355）。集数统一写成「第1季 第1集」，卡片标明电视剧、动漫、纪录片等类型，线路按画质规格命名（#1351 #1352 #1353）。修复部分服务器无法直连播放、从单集卡片打开看不到全部剧集、默认字幕语言不生效的问题（#1356 #1358 #1362 #1363）。 |
| `mobile-0.4.12` | - **推荐、无痕与共同修复** 抖音新增「App 推荐」频道，用的是抖音 App 自己的推荐流，网页版推荐总是重复时可以换着刷（#1373）。无痕模式会隐藏影视和各平台页面里的观看记录，看小说也不再留下进度（#1151）。修复 B 站收藏混入观看历史（#1366）、私信里的视频无法播放（#1324）、番茄小说章节不更新（#1319）、播放进度偶尔倒退，以及多账号同步遗漏（#758）。MyEmby `v0.1.2` 的集数、类型和线路名称更清楚（#1351 #1352 #1353）。 |
| `0.3.32` | - **官方内置 Emby 插件系统（MyEmby `v0.1.0`）与插件宿主安全升级** 插件宿主新增声明式密码配置项（`SettingKindPassword`）、`0600` 本地独立密文存储（`host.secretGet / secretSet / secretDelete`）与用户显式授权的动态私网/Tailscale/公网 Origin 放行机制，从架构层杜绝未授权内网 SSRF 与日志/异常密文泄露；正式内置 **MyEmby（`emby v0.1.0`）** 插件，支持直连自建 Emby Server 动态加载媒体库、继续观看与最近… |
| `mobile-0.4.11` | - **内置 Emby 四端闭环、微读书/番茄移动端插图修复与跨端高频遗留收口** **Emby（MyEmby `v0.1.0`）**：iOS、Android 手机与 Android TV 同步上线声明式插件设置面板、多音轨/外挂字幕切换与 Emby 自建媒体库直连播放（#1002）。**阅读器与 Android / TV 修复**：修复手机端微信读书（`v0.2.7`）长章节教程书翻页后半程插图被误判为行内小图丢弃的问题，修复番茄小说带图书籍因 `image/heic` 未向安卓 6–10 转码 JPEG 及图文混排剥图导致的无图问题（#1104）；… |

## 数据说明

- 本文件只包含自动可推导的记录；上游主线提交、版本节点、PR/issue 的详细解释与人工索引见 [EMBY_CHANGELOG.md](EMBY_CHANGELOG.md)。
- 生成脚本：`.github/scripts/update_emby_records.mjs`；工作流：`.github/workflows/emby-upstream-sync.yml`（定时 + `workflow_dispatch`）。
- 文件无运行时间戳；只有上游内容、PR/issue 状态或脚本输出变化时，工作流才会产生新的记录提交。
