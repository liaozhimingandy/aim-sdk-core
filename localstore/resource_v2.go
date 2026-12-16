// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

package localstore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Resource container v2. Unlike the v1 stream in resourcecrypt.go, every
// resource gets its own random data encryption key (DEK). The DEK is wrapped
// by the account key, so a leaked file never exposes the account key and two
// resources never share a key.
//
// Layout:
//
//	magic "aimres2"
//	uint32  resource id length, resource id bytes
//	uint32  wrapped DEK record length, nonce, sealed DEK
//	uint64  plaintext size
//	uint32  chunk size
//	repeated: uint32 record length, nonce, sealed chunk
//
// AAD binds the resource id, so moving a container to another resource or
// reordering chunks fails authentication.
const (
	resourceV2Magic     = "aimres2"
	resourceV2Version   = 2
	resourceV2ChunkSize = 64 * 1024
	maxResourceIDLen    = 512
)

// ResourceMeta describes the plaintext behind a sealed resource container.
type ResourceMeta struct {
	ResourceID string
	PlainSize  int64
	ChunkSize  int
}

// SealResource encrypts src into dst with a fresh per-resource DEK, wrapped by
// accountKey. It streams the input, so files of any size stay out of memory.
func SealResource(dst io.Writer, src io.Reader, accountKey []byte, resourceID string) (ResourceMeta, error) {
	meta := ResourceMeta{ResourceID: resourceID, ChunkSize: resourceV2ChunkSize}
	if resourceID == "" || len(resourceID) > maxResourceIDLen {
		return meta, errors.New("localstore: invalid resource id")
	}
	gcm, err := newGCM(accountKey)
	if err != nil {
		return meta, err
	}
	dek := make([]byte, 32)
	if _, err := rand.Read(dek); err != nil {
		return meta, err
	}
	wrapNonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(wrapNonce); err != nil {
		return meta, err
	}
	wrapped := gcm.Seal(nil, wrapNonce, dek, dekAAD(resourceID))

	dataGCM, err := newGCM(dek)
	if err != nil {
		return meta, err
	}

	if _, err := io.WriteString(dst, resourceV2Magic); err != nil {
		return meta, err
	}
	if err := writeLenPrefixed(dst, []byte(resourceID)); err != nil {
		return meta, err
	}
	if err := writeLenPrefixed(dst, append(append([]byte(nil), wrapNonce...), wrapped...)); err != nil {
		return meta, err
	}
	// The plaintext size and chunk size are patched after the body is written,
	// so they are reserved here and filled in at the end.
	sizeOffset, err := writeReserved(dst, 8)
	if err != nil {
		return meta, err
	}
	if err := binary.Write(dst, binary.BigEndian, uint32(resourceV2ChunkSize)); err != nil {
		return meta, err
	}

	writer, ok := dst.(io.WriterAt)
	if !ok {
		return meta, errors.New("localstore: sealed resource needs a seekable writer")
	}

	buf := make([]byte, resourceV2ChunkSize)
	var index uint32
	var total int64
	for {
		n, readErr := io.ReadFull(src, buf)
		if readErr == io.EOF {
			break
		}
		if readErr != nil && readErr != io.ErrUnexpectedEOF {
			return meta, readErr
		}
		nonce := make([]byte, dataGCM.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return meta, err
		}
		sealed := dataGCM.Seal(nil, nonce, buf[:n], chunkAAD(resourceID, index))
		record := append(append([]byte(nil), nonce...), sealed...)
		if err := writeLenPrefixed(dst, record); err != nil {
			return meta, err
		}
		total += int64(n)
		index++
		if readErr == io.ErrUnexpectedEOF {
			break
		}
	}

	var sizeBuf [8]byte
	binary.BigEndian.PutUint64(sizeBuf[:], uint64(total))
	if _, err := writer.WriteAt(sizeBuf[:], sizeOffset); err != nil {
		return meta, err
	}
	meta.PlainSize = total
	return meta, nil
}

// OpenResource decrypts a container produced by SealResource. When expectedID
// is non-empty the header id must match, which stops a container from being
// replayed into another resource slot.
func OpenResource(dst io.Writer, src io.Reader, accountKey []byte, expectedID string) (ResourceMeta, error) {
	var meta ResourceMeta
	gcm, err := newGCM(accountKey)
	if err != nil {
		return meta, err
	}
	header := make([]byte, len(resourceV2Magic))
	if _, err := io.ReadFull(src, header); err != nil {
		return meta, fmt.Errorf("localstore: read resource header: %w", err)
	}
	if string(header) != resourceV2Magic {
		return meta, errors.New("localstore: not an aim resource container")
	}
	id, err := readLenPrefixed(src, maxResourceIDLen)
	if err != nil {
		return meta, err
	}
	meta.ResourceID = string(id)
	if expectedID != "" && meta.ResourceID != expectedID {
		return meta, errors.New("localstore: resource id mismatch")
	}
	wrapRecord, err := readLenPrefixed(src, 1024)
	if err != nil {
		return meta, err
	}
	if len(wrapRecord) <= gcm.NonceSize() {
		return meta, errors.New("localstore: malformed wrapped key")
	}
	wrapNonce := wrapRecord[:gcm.NonceSize()]
	dek, err := gcm.Open(nil, wrapNonce, wrapRecord[gcm.NonceSize():], dekAAD(meta.ResourceID))
	if err != nil {
		return meta, ErrResourceAuth
	}
	dataGCM, err := newGCM(dek)
	if err != nil {
		return meta, err
	}
	var sizeBuf [8]byte
	if _, err := io.ReadFull(src, sizeBuf[:]); err != nil {
		return meta, err
	}
	meta.PlainSize = int64(binary.BigEndian.Uint64(sizeBuf[:]))
	var chunkBuf [4]byte
	if _, err := io.ReadFull(src, chunkBuf[:]); err != nil {
		return meta, err
	}
	meta.ChunkSize = int(binary.BigEndian.Uint32(chunkBuf[:]))
	if meta.ChunkSize <= 0 || meta.ChunkSize > 4*resourceV2ChunkSize {
		return meta, errors.New("localstore: malformed chunk size")
	}

	var index uint32
	var written int64
	lenBuf := make([]byte, 4)
	for {
		if _, err := io.ReadFull(src, lenBuf); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			if errors.Is(err, io.ErrUnexpectedEOF) {
				return meta, ErrResourceAuth
			}
			return meta, err
		}
		size := int(binary.BigEndian.Uint32(lenBuf))
		if size <= dataGCM.NonceSize() || size > meta.ChunkSize+dataGCM.NonceSize()+dataGCM.Overhead() {
			return meta, errors.New("localstore: malformed resource record")
		}
		record := make([]byte, size)
		if _, err := io.ReadFull(src, record); err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) {
				return meta, ErrResourceAuth
			}
			return meta, err
		}
		nonce, body := record[:dataGCM.NonceSize()], record[dataGCM.NonceSize():]
		plain, err := dataGCM.Open(nil, nonce, body, chunkAAD(meta.ResourceID, index))
		if err != nil {
			return meta, ErrResourceAuth
		}
		if _, err := dst.Write(plain); err != nil {
			return meta, err
		}
		written += int64(len(plain))
		index++
	}
	if written != meta.PlainSize {
		return meta, ErrResourceAuth
	}
	return meta, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("localstore: resource key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func dekAAD(resourceID string) []byte {
	return []byte("aim.resource.dek.v2|" + resourceID)
}

func chunkAAD(resourceID string, index uint32) []byte {
	var idx [4]byte
	binary.BigEndian.PutUint32(idx[:], index)
	return append([]byte("aim.resource.chunk.v2|"+resourceID+"|"), idx[:]...)
}

func writeLenPrefixed(w io.Writer, payload []byte) error {
	var l [4]byte
	binary.BigEndian.PutUint32(l[:], uint32(len(payload)))
	if _, err := w.Write(l[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func readLenPrefixed(r io.Reader, max int) ([]byte, error) {
	var l [4]byte
	if _, err := io.ReadFull(r, l[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint32(l[:]))
	if n <= 0 || n > max {
		return nil, errors.New("localstore: malformed length prefix")
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func writeReserved(w io.Writer, n int) (int64, error) {
	seeker, ok := w.(io.WriteSeeker)
	if !ok {
		return 0, errors.New("localstore: sealed resource needs a seekable writer")
	}
	pos, err := seeker.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	if _, err := w.Write(make([]byte, n)); err != nil {
		return 0, err
	}
	return pos, nil
}
