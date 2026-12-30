package app

func init() {
	for zh, en := range map[string]string{
		"查看在看": "Open watching", "查看待看": "Open watchlist", "查看订阅": "Open subscriptions", "查看媒体库": "Open libraries",
		"凭据无效或已过期（401）":   "Credentials invalid or expired (401)",
		"来源拒绝访问（403）":     "Source denied access (403)",
		"来源没有此作品（404）":    "Title not found at source (404)",
		"来源限流，请稍后重试（429）": "Source rate limited; retry later (429)",
		"来源服务暂时异常":        "Source service temporarily unavailable",
		"请求超时，请检查网络路径":    "Request timed out; check the network route",
		"域名或连接失败，请检查网络":   "DNS or connection failed; check your network",
		"自定义 API 地址格式不正确": "Invalid custom API address",
		"响应不是有效的作品数据":     "Response is not valid title metadata",
		"作品标识冲突，未采用评分":    "Conflicting title identifiers; rating not used",
		"已从官方公开页面取得":      "Retrieved from the official public page",
		"TMDB API：":       "TMDB API: ", "公开页面：": "Public page: ",
		"优先使用当前 Emby 版本提供的原生标记；缺失时可查询公共时间点。手动规则优先，不猜片头起点。": "Use the selected Emby version's markers first, then optional public markers. Manual rules take priority; intro starts are never guessed.",
		"公共时间点查询":            "Public marker lookup",
		"公共查询已关闭，仍使用服务器标记":   "Public lookup is off; server markers still apply",
		"已取得当前版本的 Emby 标记":   "Emby markers available for this version",
		"已取得 TheIntroDB 时间点": "TheIntroDB markers available",
		"评分优先使用已知身份和本地缓存。TMDB API 不可用时尝试官方公开页面；平台和精确排期仍需可用 API。拒绝访问、限流和未匹配不会伪装成有效评分。": "Ratings use known identities and local caches. If the TMDB API fails, its official public page is tried; providers and schedules still require the API. Access denial, rate limits and unmatched titles never produce invented ratings.",
		"重试加载": "Retry loading", "推荐加载已暂停，请刷新后重试": "Loading paused; refresh to retry",
		"选集预览": "Episode preview", "关闭选集预览": "Close episode preview",
	} {
		enText[zh] = en
	}
}
