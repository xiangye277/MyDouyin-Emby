//go:build windows

package plugin

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var setupDPAPIEntropy = []byte("MyDouyin.PluginSetup.v1")

func setupBlob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

// protectSecret seals a setup value with DPAPI bound to the current Windows
// user, so a copied profile cannot be replayed on another machine or account.
func protectSecret(_ string, plaintext []byte) ([]byte, error) {
	if len(plaintext) == 0 {
		return nil, errors.New("empty setup secret")
	}
	var out windows.DataBlob
	err := windows.CryptProtectData(
		setupBlob(plaintext), nil, setupBlob(setupDPAPIEntropy), 0, nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN, &out,
	)
	if err != nil {
		return nil, fmt.Errorf("dpapi protect: %w", err)
	}
	defer func() {
		if out.Data != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
		}
	}()
	sealed := make([]byte, out.Size)
	copy(sealed, unsafe.Slice(out.Data, out.Size))
	return sealed, nil
}

func unprotectSecret(_ string, ciphertext []byte) ([]byte, error) {
	if len(ciphertext) == 0 {
		return nil, errors.New("empty setup secret")
	}
	var out windows.DataBlob
	err := windows.CryptUnprotectData(
		setupBlob(ciphertext), nil, setupBlob(setupDPAPIEntropy), 0, nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN, &out,
	)
	if err != nil {
		return nil, fmt.Errorf("dpapi unprotect: %w", err)
	}
	defer func() {
		if out.Data != nil {
			clear(unsafe.Slice(out.Data, out.Size))
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
		}
	}()
	plain := make([]byte, out.Size)
	copy(plain, unsafe.Slice(out.Data, out.Size))
	return plain, nil
}
