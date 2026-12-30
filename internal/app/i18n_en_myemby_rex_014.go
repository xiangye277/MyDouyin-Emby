package app

func init() {
	for zh, en := range map[string]string{
		"正在热映": "Now in cinemas", "正在播出": "On the air", "沉浸探索": "Immersive picks", "本周趋势": "Trending this week", "今日动漫": "Animation today", "热门人物": "Popular people", "播出平台": "Networks", "分类浏览": "Browse genres", "电影公司": "Movie studios",
		"本库暂无匹配作品": "No matching titles in this library", "暂无观看进度": "Nothing to resume", "正在匹配媒体库…": "Matching your library…", "暂未取得片单": "List temporarily unavailable", "北京院线": "Beijing cinemas", "正在整理…": "Preparing…", "媒体库未提供关联资料": "No associations provided by the library", "关闭片单": "Close list", "片单暂不可用，请检查数据接口": "List unavailable; check the data source",
		"候选片单只按作品标识匹配已启用的媒体库。未匹配的作品不会出现在推荐中。": "Only verified IDs in enabled Emby libraries appear in recommendations.", "本库查询失败": "Library lookup failed", " · 匹配 %d 部": " · %d library matches", "部分结果": "Partial results",
		"首页只展示已匹配到当前 Emby 库的作品。按模块查看数据能力或复制 Rex 订阅地址。": "The home feed shows matched Emby titles. Open a module to view its capabilities or copy its Rex subscription URL.", "复制 Rex 订阅地址": "Copy Rex subscription URL", "已复制，可在 Rex 的模块页导入": "Copied. Import from the Modules page in Rex.", "Rex 专用格式 · 可复制订阅地址，在 Rex 中导入": "Rex format · Copy the subscription URL and import in Rex",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
