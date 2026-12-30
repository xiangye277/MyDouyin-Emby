package app

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"

	"github.com/egoist/mygo/ui"
)

type embyRexModule struct {
	Index          int      `json:"index"`
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	File           string   `json:"file"`
	Providers      []string `json:"providers"`
	Functions      []string `json:"functions"`
	Embedded       bool     `json:"embedded"`
	Executable     bool     `json:"executable"`
	Encrypted      bool     `json:"encrypted"`
	Status         string   `json:"status"`
	Reason         string   `json:"reason"`
	FunctionStates map[string]struct {
		Executable bool   `json:"executable"`
		Verified   bool   `json:"verified"`
		Reason     string `json:"reason"`
	} `json:"functionStates"`
	Metadata json.RawMessage `json:"metadata"`
}

type embyRexResDoc struct {
	Count     int               `json:"count"`
	Providers []embyRexProvider `json:"providers"`
	Modules   []embyRexModule   `json:"modules"`
}

type embyRexProvider struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Modules []string `json:"modules"`
}

// This credential remains exclusively for the optional authenticated external
// gateway. The separately embedded module snapshot does not use or expose it.
func rexMasterKey() []byte {
	raw := strings.TrimSpace(os.Getenv("REX_RESOURCES_MASTER_KEY"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("REX_RESOURCE_KEY"))
	}
	if raw == "" {
		return nil
	}
	if len(raw) == 64 {
		if b, err := hex.DecodeString(raw); err == nil {
			return b
		}
	}
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b
	}
	return nil
}

// Legacy routes use the same nonblocking local/remote source selection.
func (a *app) pluginEmbyResourcesView(c *ui.Context, p *pluginApp) {
	a.pluginEmbyRexResourcesView(c, p)
}
