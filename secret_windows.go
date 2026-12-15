//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// protectBlob encrypts credential bytes with the current Windows user's DPAPI
// key (CryptProtectData, CRYPTPROTECT_UI_FORBIDDEN). The ciphertext is only
// decryptable by the same user on the same machine; copying the file elsewhere
// yields an undecryptable blob that the reader rejects rather than silently
// re-registering.
func protectBlob(plaintext []byte) ([]byte, error) {
	var in windows.DataBlob
	if len(plaintext) > 0 {
		in.Data = &plaintext[0]
		in.Size = uint32(len(plaintext))
	}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

// unprotectBlob reverses protectBlob.
func unprotectBlob(ciphertext []byte) ([]byte, error) {
	if len(ciphertext) == 0 {
		return nil, nil
	}
	in := windows.DataBlob{
		Data: &ciphertext[0],
		Size: uint32(len(ciphertext)),
	}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
