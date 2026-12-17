package qrengine

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

//go:embed assets/models.bin
var encryptedModelBlob []byte

type modelBuffers struct {
	detCfg     []byte
	detWeights []byte
	srCfg      []byte
	srWeights  []byte
}

func loadModelBuffers() (*modelBuffers, error) {
	key := deriveAssetKey()
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("init cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init gcm: %w", err)
	}
	nonceSize := gcm.NonceSize()
	if len(encryptedModelBlob) <= nonceSize {
		return nil, errors.New("embedded engine asset is corrupted")
	}

	nonce := encryptedModelBlob[:nonceSize]
	ciphertext := encryptedModelBlob[nonceSize:]
	compressed, err := gcm.Open(nil, nonce, ciphertext, []byte("micros-scan-qr-v1"))
	if err != nil {
		return nil, fmt.Errorf("decrypt engine asset: %w", err)
	}

	zr, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("open compressed asset: %w", err)
	}
	defer zr.Close()

	var parts [4][]byte
	for i := 0; i < 4; i++ {
		var length uint32
		if err := binary.Read(zr, binary.BigEndian, &length); err != nil {
			return nil, fmt.Errorf("read asset header %d: %w", i, err)
		}
		if length == 0 || length > 64<<20 {
			return nil, fmt.Errorf("invalid asset segment %d size %d", i, length)
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(zr, buf); err != nil {
			return nil, fmt.Errorf("read asset segment %d: %w", i, err)
		}
		parts[i] = buf
	}

	return &modelBuffers{
		detCfg:     parts[0],
		detWeights: parts[1],
		srCfg:      parts[2],
		srWeights:  parts[3],
	}, nil
}

func deriveAssetKey() [32]byte {
	a := []byte{0x4d, 0x73, 0x21, 0x9a, 0x5c, 0x0e, 0x81, 0x3b, 0xf2, 0x64, 0x19, 0xd7, 0x48, 0xa3, 0x70, 0x2e}
	b := []byte{0x18, 0xc5, 0x6f, 0x33, 0x91, 0x4a, 0xe0, 0x7d, 0x22, 0x8b, 0x55, 0x0c, 0xfe, 0x41, 0x96, 0xb3}
	buf := make([]byte, 32)
	for i := 0; i < 16; i++ {
		buf[i] = a[i] ^ 0x5a
		buf[16+i] = b[i] ^ 0xa5
	}
	return sha256.Sum256(buf)
}
