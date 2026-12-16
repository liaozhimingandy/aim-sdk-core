// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

package localstore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Resource file encryption primitives. Files are encrypted in fixed-size chunks
// with AES-256-GCM so large videos never need to be loaded into memory. Each
// chunk has its own random nonce and is authenticated independently.
const (
	resourceMagic     = "aimres1"
	resourceChunkSize = 64 * 1024
	// AccountResourceKeyName is the KeyProvider entry that wraps per-account
	// resource keys.
	AccountResourceKeyName = "account_data"
)

// ErrResourceAuth means a resource chunk failed authentication (wrong key or
// tampering).
var ErrResourceAuth = errors.New("localstore: resource authentication failed")

// ResourceKey derives a per-account resource key from the account-scoped
// provider key and the LocalAccountID, so two accounts never share a data key.
func ResourceKey(kp KeyProvider, localAccountID string) ([]byte, error) {
	if kp == nil {
		return nil, ErrKeyUnavailable
	}
	if err := ValidateLocalAccountID(localAccountID); err != nil {
		return nil, err
	}
	base, err := kp.GetKey(AccountResourceKeyName)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(append(append([]byte("aim.resource.v1|"), base...), []byte(localAccountID)...))
	return sum[:], nil
}

// EncryptResourceFile encrypts src into dst. The output is
// magic || chunk records, where each record is uint32 length || nonce || ciphertext.
func EncryptResourceFile(dst io.Writer, src io.Reader, key []byte) error {
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(dst, resourceMagic); err != nil {
		return err
	}
	buf := make([]byte, resourceChunkSize)
	for {
		n, readErr := io.ReadFull(src, buf)
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil && readErr != io.ErrUnexpectedEOF {
			return readErr
		}
		nonce := make([]byte, gcm.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return err
		}
		sealed := gcm.Seal(nil, nonce, buf[:n], nonce)
		record := make([]byte, 4)
		binary.BigEndian.PutUint32(record, uint32(len(nonce)+len(sealed)))
		if _, err := dst.Write(record); err != nil {
			return err
		}
		if _, err := dst.Write(nonce); err != nil {
			return err
		}
		if _, err := dst.Write(sealed); err != nil {
			return err
		}
		if readErr == io.ErrUnexpectedEOF {
			return nil
		}
	}
}

// DecryptResourceFile decrypts a file produced by EncryptResourceFile.
func DecryptResourceFile(dst io.Writer, src io.Reader, key []byte) error {
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	header := make([]byte, len(resourceMagic))
	if _, err := io.ReadFull(src, header); err != nil {
		return fmt.Errorf("localstore: read resource header: %w", err)
	}
	if string(header) != resourceMagic {
		return errors.New("localstore: not an AIM resource file")
	}
	lenBuf := make([]byte, 4)
	for {
		if _, err := io.ReadFull(src, lenBuf); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		size := int(binary.BigEndian.Uint32(lenBuf))
		if size <= gcm.NonceSize() || size > resourceChunkSize+gcm.NonceSize()+gcm.Overhead() {
			return errors.New("localstore: malformed resource record")
		}
		record := make([]byte, size)
		if _, err := io.ReadFull(src, record); err != nil {
			return err
		}
		nonce, body := record[:gcm.NonceSize()], record[gcm.NonceSize():]
		plain, err := gcm.Open(nil, nonce, body, nonce)
		if err != nil {
			return ErrResourceAuth
		}
		if _, err := dst.Write(plain); err != nil {
			return err
		}
	}
}
