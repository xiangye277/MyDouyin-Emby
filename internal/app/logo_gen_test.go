package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// EMBY_ICON=1 go test ./internal/app -run TestRenderEmbyLogo draws the mode's
// badge from resources/emby-icon.svg into emby_logo.png: the SVG is the source
// of truth, the PNG is what the binary embeds.
func TestRenderEmbyLogo(t *testing.T) {
	if os.Getenv("EMBY_ICON") == "" {
		t.Skip("EMBY_ICON unset")
	}
	svg, err := os.ReadFile(filepath.Join("..", "..", "resources", "emby-icon.svg"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := ui.ParseSVG(svg)
	if err != nil {
		t.Fatal(err)
	}
	const px = 256
	img := s.Image(px, px, nil)
	out := filepath.Join("emby_logo.png")
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(out); err != nil || st.Size() < 2000 {
		t.Fatalf("the icon is %v, %v", st, err)
	}
}
