package app

// TMDB answers in the viewer's language for names — a title, a synopsis, a cast
// member — but its countries, languages, studios and keywords come back in
// English whatever language is asked for. A page that says 「Japan」 beside 「剧情」
// is half-translated, so the words a Chinese viewer cannot read are turned here.

import "strings"

// embyCountryZh is a country as a Chinese page writes it.
var embyCountryZh = map[string]string{
	"china": "中国", "hong kong": "中国香港", "taiwan": "中国台湾", "macao": "中国澳门",
	"japan": "日本", "south korea": "韩国", "korea": "韩国", "north korea": "朝鲜",
	"united states of america": "美国", "united states": "美国", "usa": "美国",
	"canada": "加拿大", "united kingdom": "英国", "great britain": "英国",
	"france": "法国", "germany": "德国", "italy": "意大利", "spain": "西班牙",
	"portugal": "葡萄牙", "netherlands": "荷兰", "belgium": "比利时",
	"switzerland": "瑞士", "austria": "奥地利", "sweden": "瑞典", "norway": "挪威",
	"denmark": "丹麦", "finland": "芬兰", "iceland": "冰岛", "ireland": "爱尔兰",
	"poland": "波兰", "czech republic": "捷克", "czechia": "捷克", "hungary": "匈牙利",
	"romania": "罗马尼亚", "greece": "希腊", "turkey": "土耳其", "russia": "俄罗斯",
	"ukraine": "乌克兰", "india": "印度", "pakistan": "巴基斯坦", "thailand": "泰国",
	"vietnam": "越南", "singapore": "新加坡", "malaysia": "马来西亚",
	"indonesia": "印度尼西亚", "philippines": "菲律宾", "myanmar": "缅甸",
	"cambodia": "柬埔寨", "laos": "老挝", "mongolia": "蒙古", "nepal": "尼泊尔",
	"australia": "澳大利亚", "new zealand": "新西兰", "brazil": "巴西",
	"argentina": "阿根廷", "mexico": "墨西哥", "chile": "智利", "colombia": "哥伦比亚",
	"peru": "秘鲁", "uruguay": "乌拉圭", "venezuela": "委内瑞拉", "cuba": "古巴",
	"egypt": "埃及", "south africa": "南非", "nigeria": "尼日利亚", "morocco": "摩洛哥",
	"israel": "以色列", "iran": "伊朗", "iraq": "伊拉克", "saudi arabia": "沙特阿拉伯",
	"united arab emirates": "阿联酋", "qatar": "卡塔尔", "lebanon": "黎巴嫩",
	"kazakhstan": "哈萨克斯坦", "georgia": "格鲁吉亚", "armenia": "亚美尼亚",
}

// embyLanguageZh is a language as a Chinese page writes it.
var embyLanguageZh = map[string]string{
	"chinese": "汉语", "mandarin": "汉语", "cantonese": "粤语", "japanese": "日语",
	"korean": "韩语", "english": "英语", "french": "法语", "german": "德语",
	"spanish": "西班牙语", "castilian": "西班牙语", "italian": "意大利语",
	"portuguese": "葡萄牙语", "russian": "俄语", "arabic": "阿拉伯语",
	"hindi": "印地语", "thai": "泰语", "vietnamese": "越南语", "turkish": "土耳其语",
	"dutch": "荷兰语", "swedish": "瑞典语", "norwegian": "挪威语", "danish": "丹麦语",
	"finnish": "芬兰语", "polish": "波兰语", "czech": "捷克语", "hungarian": "匈牙利语",
	"greek": "希腊语", "hebrew": "希伯来语", "persian": "波斯语", "indonesian": "印尼语",
	"malay": "马来语", "tagalog": "他加禄语", "ukrainian": "乌克兰语",
	"romanian": "罗马尼亚语", "tamil": "泰米尔语", "telugu": "泰卢固语",
	"bengali": "孟加拉语", "urdu": "乌尔都语", "latin": "拉丁语", "icelandic": "冰岛语",
}

// embyCompanyZh is a studio a Chinese page names in Chinese. It is deliberately
// short: a wrong translation is worse than an English name, so only the houses
// everybody already calls by a Chinese name are here.
var embyCompanyZh = map[string]string{
	"walt disney pictures": "迪士尼", "walt disney animation studios": "迪士尼动画",
	"disney": "迪士尼", "pixar": "皮克斯", "pixar animation studios": "皮克斯",
	"marvel studios": "漫威影业", "marvel entertainment": "漫威",
	"lucasfilm": "卢卡斯影业", "lucasfilm ltd.": "卢卡斯影业",
	"warner bros. pictures": "华纳兄弟", "warner bros.": "华纳兄弟",
	"warner bros. animation": "华纳动画", "dc films": "DC 影业", "dc comics": "DC 漫画",
	"universal pictures": "环球影业", "universal animation": "环球动画",
	"dreamworks animation": "梦工厂", "dreamworks pictures": "梦工厂",
	"columbia pictures": "哥伦比亚影业", "sony pictures": "索尼影业",
	"sony pictures animation": "索尼动画", "screen gems": "索尼经典",
	"paramount": "派拉蒙", "paramount pictures": "派拉蒙", "nickelodeon": "尼克儿童",
	"20th century fox": "二十世纪福克斯", "20th century studios": "二十世纪影业",
	"twentieth century fox film corporation": "二十世纪福克斯",
	"metro-goldwyn-mayer":                    "米高梅", "mgm": "米高梅", "lionsgate": "狮门影业",
	"a24": "A24", "new line cinema": "新线影业", "focus features": "焦点影业",
	"studio ghibli": "吉卜力工作室", "ghibli": "吉卜力工作室", "toho": "东宝",
	"toho co., ltd.": "东宝", "shochiku": "松竹", "kadokawa": "角川",
	"toei animation": "东映动画", "toei company": "东映", "madhouse": "疯屋",
	"bones": "BONES", "kyoto animation": "京都动画", "ufotable": "ufotable",
	"sunrise": "日升", "production i.g": "Production I.G", "mapa": "MAPPA",
	"bbc": "BBC", "bbc films": "BBC 影业", "netflix": "Netflix",
	"amazon studios": "亚马逊影业", "apple studios": "苹果影业",
	"hbo": "HBO", "hbo max": "HBO Max", "showtime": "Showtime", "amc": "AMC",
	"cctv": "中央电视台", "china central television": "中央电视台",
	"iqiyi": "爱奇艺", "tencent video": "腾讯视频", "youku": "优酷",
	"mango tv": "芒果TV", "bilibili": "哔哩哔哩", "hunan broadcasting system": "湖南卫视",
	"zhejiang television": "浙江卫视", "jiangsu broadcasting corporation": "江苏广电",
}

// embyKeywordZh is a keyword as a Chinese page writes it. TMDB files films under
// English words only, and a Chinese page shows the ones it can say in Chinese;
// a tag nobody translated is left out rather than printed in English.
var embyKeywordZh = map[string]string{
	"based on novel or book": "改编自小说", "based on novel": "改编自小说",
	"based on true story": "真实事件", "true story": "真实事件", "biography": "传记",
	"sequel": "续集", "prequel": "前传", "remake": "翻拍", "reboot": "重启",
	"3d animation": "3D 动画", "animation": "动画", "anime": "动画",
	"stop motion": "定格动画", "hand drawn animation": "手绘动画",
	"martial arts": "武侠", "kung fu": "功夫", "samurai": "武士", "sword fight": "剑术",
	"revenge": "复仇", "murder": "谋杀", "serial killer": "连环杀手", "detective": "侦探",
	"police": "警察", "heist": "劫案", "mafia": "黑帮", "gangster": "黑道",
	"war": "战争", "world war ii": "二战", "world war i": "一战", "soldier": "军人",
	"space": "太空", "space travel": "星际旅行", "alien": "外星人", "robot": "机器人",
	"artificial intelligence": "人工智能", "time travel": "时间旅行", "dystopia": "反乌托邦",
	"post-apocalyptic": "末日之后", "magic": "魔法", "witch": "女巫", "dragon": "龙",
	"monster": "怪物", "zombie": "丧尸", "vampire": "吸血鬼", "ghost": "鬼魂",
	"supernatural": "超自然", "superhero": "超级英雄", "survival": "求生",
	"coming of age": "成长", "teenage": "青春", "high school": "高中", "college": "大学",
	"family": "家庭", "father daughter relationship": "父女", "father son relationship": "父子",
	"mother daughter relationship": "母女", "mother son relationship": "母子",
	"marriage": "婚姻", "divorce": "离婚", "love": "爱情", "romance": "爱情",
	"sport": "体育", "boxing": "拳击", "basketball": "篮球", "football": "橄榄球",
	"soccer": "足球", "baseball": "棒球", "music": "音乐", "dancing": "舞蹈",
	"singing": "歌唱", "painting": "绘画", "writer": "作家", "journalism": "新闻业",
	"politics": "政治", "election": "选举", "corruption": "腐败", "courtroom": "法庭",
	"trial": "审判", "prison": "监狱", "hospital": "医院", "doctor": "医生",
	"nurse": "护士", "school": "校园", "teacher": "教师", "childhood": "童年",
	"memory": "记忆", "dream": "梦境", "nightmare": "噩梦", "insomnia": "失眠",
	"road trip": "公路旅行", "small town": "小镇", "countryside": "乡村", "city": "城市",
	"new york city": "纽约", "los angeles": "洛杉矶", "tokyo": "东京", "london": "伦敦",
	"paris": "巴黎", "hong kong": "香港", "shanghai": "上海", "beijing": "北京",
	"based on manga": "改编自漫画", "based on comic": "改编自漫画",
	"based on video game": "改编自游戏", "based on tv series": "改编自剧集",
	"costume drama": "古装", "period drama": "年代剧", "historical": "历史",
	"historical fiction": "历史虚构", "ming dynasty": "明朝", "qing dynasty": "清朝",
	"song dynasty": "宋朝", "tang dynasty": "唐朝", "three kingdoms": "三国",
	"palace": "宫廷", "emperor": "帝王", "princess": "公主", "swordsman": "剑客",
	"wuxia": "武侠", "jianghu": "江湖", "chinese": "中国", "food": "美食",
	"cooking": "烹饪", "restaurant": "餐厅", "chef": "厨师", "animal": "动物",
	"dog": "狗", "cat": "猫", "horse": "马", "sea": "海洋", "ocean": "海洋",
	"island": "岛屿", "mountain": "山", "forest": "森林", "desert": "沙漠",
	"snow": "雪", "winter": "冬天", "summer": "夏天", "rain": "雨",
	"climate change": "气候变化", "nature": "自然", "wildlife": "野生动物",
}

// embyZh turns a country, a language, a company or a keyword into Chinese where
// a Chinese name is known, and returns "" for a keyword it cannot say — a page
// shows no keyword rather than an English one.
func embyCountryZhOf(name string) string {
	if uiEnglish.Load() {
		return name
	}
	if zh, ok := embyCountryZh[strings.ToLower(strings.TrimSpace(name))]; ok {
		return zh
	}
	return name
}

func embyLanguageZhOf(name string) string {
	if uiEnglish.Load() {
		return name
	}
	if zh, ok := embyLanguageZh[strings.ToLower(strings.TrimSpace(name))]; ok {
		return zh
	}
	for key, zh := range embyLanguageZh {
		if strings.Contains(strings.ToLower(name), key) {
			return zh
		}
	}
	return name
}

func embyCompanyZhOf(name string) string {
	if uiEnglish.Load() {
		return name
	}
	key := strings.ToLower(strings.TrimSpace(name))
	if zh, ok := embyCompanyZh[key]; ok {
		return zh
	}
	// A studio often writes its legal name after a comma: 松竹株式会社, or
	// "Walt Disney Animation Studios, Inc.". The head is what people call it.
	if i := strings.IndexAny(key, ",，"); i > 0 {
		if zh, ok := embyCompanyZh[strings.TrimSpace(key[:i])]; ok {
			return zh
		}
	}
	for k, zh := range embyCompanyZh {
		if len(k) >= 5 && strings.HasPrefix(key, k) {
			return zh
		}
	}
	return name
}

// embyKeywordsZh is the keywords a page can say in Chinese, in TMDB's order.
func embyKeywordsZh(words []string) []string {
	if uiEnglish.Load() {
		// The words are TMDB's own English; in English they are shown as
		// they came, which needs no table.
		return embyUniqueZh(words)
	}
	out := make([]string, 0, len(words))
	for _, w := range words {
		key := strings.ToLower(strings.TrimSpace(w))
		if zh, ok := embyKeywordZh[key]; ok {
			out = append(out, zh)
			continue
		}
		if hasHanText(w) {
			out = append(out, w)
		}
	}
	return embyUniqueZh(out)
}

// embyUniqueZh drops the words a translation made equal: 爱情 for both romance
// and love would be said twice.
func embyUniqueZh(words []string) []string {
	seen := map[string]bool{}
	out := words[:0]
	for _, w := range words {
		if w == "" || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// embyPlacesZh turns a list of places or languages into Chinese, deduplicated.
func embyPlacesZh(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, embyCountryZhOf(n))
	}
	return embyUniqueZh(out)
}

func embyLanguagesZh(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, embyLanguageZhOf(n))
	}
	return embyUniqueZh(out)
}

// embyNetworksZh turns a broadcaster into Chinese: 中央电视台 is written by its
// channel, and a name already in Chinese is left as it is.
func embyNetworksZh(names []string) []string {
	if uiEnglish.Load() {
		return embyUniqueZh(names)
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		s := strings.TrimSpace(n)
		lower := strings.ToLower(s)
		switch {
		case strings.HasPrefix(lower, "cctv-"):
			out = append(out, "央视 "+strings.ToUpper(strings.TrimPrefix(lower, "cctv-")))
		case lower == "cctv":
			out = append(out, "中央电视台")
		default:
			out = append(out, embyCompanyZhOf(s))
		}
	}
	return embyUniqueZh(out)
}

// embyCompaniesZh turns studios into Chinese where they have a Chinese name.
func embyCompaniesZh(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, embyCompanyZhOf(n))
	}
	return embyUniqueZh(out)
}
