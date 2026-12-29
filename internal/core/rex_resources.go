package core

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type rexResourceEnvelope struct {
	V    int    `json:"v"`
	Alg  string `json:"alg"`
	Kid  string `json:"kid"`
	Ts   int64  `json:"ts"`
	Exp  int64  `json:"exp"`
	Salt string `json:"salt"`
	IV   string `json:"iv"`
	Tag  string `json:"tag"`
	Data string `json:"data"`
}

// RexDecryptResources decrypts GET /v1/resources. The master key is the same
// 32-byte REX_RESOURCES_MASTER_KEY configured on the gateway; no key is saved.
func RexDecryptResources(master []byte, body []byte, now time.Time) ([]byte, error) {
	if len(master) != 32 {
		return nil, errors.New("resource master key must be 32 bytes")
	}
	var env rexResourceEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	if env.V != 2 || env.Alg != "HKDF-SHA256+AES-256-GCM" {
		return nil, errors.New("unsupported resource envelope")
	}
	if now.UnixMilli() > env.Exp {
		return nil, errors.New("resource envelope expired")
	}
	salt, err := base64.StdEncoding.DecodeString(env.Salt)
	if err != nil || len(salt) == 0 {
		return nil, errors.New("resource salt invalid")
	}
	iv, err := base64.StdEncoding.DecodeString(env.IV)
	if err != nil {
		return nil, errors.New("resource iv invalid")
	}
	tag, err := base64.StdEncoding.DecodeString(env.Tag)
	if err != nil {
		return nil, errors.New("resource tag invalid")
	}
	data, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return nil, errors.New("resource data invalid")
	}
	key := hkdfSHA256(master, salt, []byte("rex-resources-v1"), 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	sealed := append(append([]byte(nil), data...), tag...)
	aad := []byte("rex-resources-v1:" + env.Kid + ":" + itoa64(env.Ts) + ":" + itoa64(env.Exp))
	plain, err := gcm.Open(nil, iv, sealed, aad)
	if err != nil {
		return nil, errors.New("resource authentication failed")
	}
	return plain, nil
}

// RexFetchResources requests GET /v1/resources and decrypts the v2 envelope
// entirely in memory. base defaults to http://127.0.0.1:8787.
func RexFetchResources(ctx context.Context, base string, master []byte) ([]byte, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "http://127.0.0.1:8787"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/resources", nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("resources request failed: " + strconv.Itoa(resp.StatusCode) + " " + strings.TrimSpace(string(body)))
	}
	return RexDecryptResources(master, body, time.Now())
}

// RexRun calls POST /v1/rex/run with a fresh nonce and X-Rex-Auth signature.
func RexRun(ctx context.Context, base string, master []byte, module, function string, params map[string]any) ([]byte, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "http://127.0.0.1:8787"
	}
	nonceBytes := make([]byte, 12)
	if _, err := rand.Read(nonceBytes); err != nil {
		return nil, err
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)
	body, err := json.Marshal(map[string]any{"module": module, "function": function, "params": params})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/rex/run", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Rex-Auth", RexRunAuth(master, time.Now().UnixMilli(), nonce, module, function))
	resp, err := (&http.Client{Timeout: 45 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("rex run failed: " + strconv.Itoa(resp.StatusCode) + " " + strings.TrimSpace(string(out)))
	}
	return out, nil
}

// RexRunAuth returns the X-Rex-Auth value accepted by POST /v1/rex/run.
func RexRunAuth(master []byte, ts int64, nonce, module, function string) string {
	mac := hmac.New(sha256.New, master)
	mac.Write([]byte("rex-run-v1|" + itoa64(ts) + "|" + nonce + "|" + module + "|" + function))
	return "v1." + itoa64(ts) + "." + nonce + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func hkdfSHA256(secret, salt, info []byte, length int) []byte {
	extract := hmac.New(sha256.New, salt)
	extract.Write(secret)
	prk := extract.Sum(nil)
	var out, prev []byte
	for counter := byte(1); len(out) < length; counter++ {
		expand := hmac.New(sha256.New, prk)
		expand.Write(prev)
		expand.Write(info)
		expand.Write([]byte{counter})
		prev = expand.Sum(nil)
		out = append(out, prev...)
	}
	return out[:length]
}

func itoa64(n int64) string {
	return strconv.FormatInt(n, 10)
}
