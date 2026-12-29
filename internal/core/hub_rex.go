package core

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
)

func rexClientMasterKey() []byte {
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

func rexGatewayBase() string {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("MYEMBY_GATEWAY_URL")), "/")
	if base == "" {
		return "http://127.0.0.1:8787"
	}
	return base
}

func (c *Core) rexResourcesHTTP(r *http.Request) (any, error) {
	if r.Method != http.MethodGet {
		return nil, errBadRequest("仅支持 GET")
	}
	key := rexClientMasterKey()
	if len(key) != 32 {
		return nil, errors.New("REX_RESOURCES_MASTER_KEY 未配置或不是 32 字节")
	}
	plain, err := RexFetchResources(r.Context(), rexGatewayBase(), key)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Core) rexRunHTTP(r *http.Request) (any, error) {
	if r.Method != http.MethodPost {
		return nil, errBadRequest("仅支持 POST")
	}
	var req struct {
		Module   string         `json:"module"`
		Function string         `json:"function"`
		Params   map[string]any `json:"params"`
	}
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	key := rexClientMasterKey()
	if len(key) != 32 {
		return nil, errors.New("REX_RESOURCES_MASTER_KEY 未配置或不是 32 字节")
	}
	out, err := RexRun(r.Context(), rexGatewayBase(), key, req.Module, req.Function, req.Params)
	if err != nil {
		return nil, err
	}
	var data any
	if err := json.Unmarshal(out, &data); err != nil {
		return nil, err
	}
	return data, nil
}
