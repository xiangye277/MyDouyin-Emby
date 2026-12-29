package app

import (
	"bytes"
	"embed"
	"image"
	_ "image/png"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

//go:embed assets/platform_logos/*.png
var platformLogoFS embed.FS

var platformLogoCache sync.Map // key -> *ui.Bitmap

func normalizePlatformName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	replacer := strings.NewReplacer(" ", "", "+", "", "-", "", "_", "", "·", "", "（", "(", "）", ")")
	return replacer.Replace(name)
}

func platformLogoKey(name string) string {
	n := normalizePlatformName(name)
	switch {
	case strings.Contains(n, "netflix") || strings.Contains(n, "奈飞"):
		return "netflix"
	case strings.Contains(n, "disney") || strings.Contains(n, "迪士尼"):
		return "disney_plus"
	case strings.Contains(n, "hbo") || n == "max":
		return "hbo_max"
	case strings.Contains(n, "appletv") || strings.Contains(n, "apple"):
		return "apple_tv"
	case strings.Contains(n, "primevideo") || strings.Contains(n, "amazon"):
		return "prime_video"
	case strings.Contains(n, "hulu"):
		return "hulu"
	case strings.Contains(n, "crunchyroll"):
		return "crunchyroll"
	case strings.Contains(n, "peacock"):
		return "peacock"
	case strings.Contains(n, "paramount"):
		return "paramount_plus"
	case strings.Contains(n, "爱奇艺") || strings.Contains(n, "iqiyi"):
		return "iqiyi"
	case strings.Contains(n, "腾讯") || strings.Contains(n, "tencent") || strings.Contains(n, "wetv"):
		return "tencent_video"
	case strings.Contains(n, "优酷") || strings.Contains(n, "youku"):
		return "youku"
	case strings.Contains(n, "芒果") || strings.Contains(n, "mgtv") || strings.Contains(n, "mango"):
		return "mgtv"
	case strings.Contains(n, "哔哩") || strings.Contains(n, "bilibili") || n == "b站":
		return "bilibili"
	}
	return ""
}

// embyPlatformLogoBitmap returns an embedded brand logo for known platforms.
func embyPlatformLogoBitmap(name string) *ui.Bitmap {
	key := platformLogoKey(name)
	if key == "" {
		return nil
	}
	if v, ok := platformLogoCache.Load(key); ok {
		return v.(*ui.Bitmap)
	}
	raw, err := platformLogoFS.ReadFile("assets/platform_logos/" + key + ".png")
	if err != nil {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	bmp := ui.NewBitmap(img)
	platformLogoCache.Store(key, bmp)
	return bmp
}

// embyDisplayPlatforms normalizes metadata without implying availability on
// platforms that the metadata does not name.
func embyDisplayPlatforms(platforms []plugin.PlatformLogo) []plugin.PlatformLogo {
	const maxPlatforms = 5
	out := make([]plugin.PlatformLogo, 0, maxPlatforms)
	seen := map[string]bool{}
	add := func(name, logoURL string) {
		name = strings.TrimSpace(name)
		if name == "" || len(out) >= maxPlatforms {
			return
		}
		key := platformLogoKey(name)
		dedupe := key
		if dedupe == "" {
			dedupe = strings.ToLower(name)
		}
		if seen[dedupe] {
			return
		}
		seen[dedupe] = true
		out = append(out, plugin.PlatformLogo{Name: name, LogoURL: strings.TrimSpace(logoURL)})
	}
	for _, p := range platforms {
		add(p.Name, p.LogoURL)
	}
	return out
}
