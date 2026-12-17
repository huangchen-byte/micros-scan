package main

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// pack-models packs and encrypts the 4 raw model files into a single
// compressed AES-256-GCM binary blob so no plaintext model files are embedded
// or written to disk at runtime.
func main() {
	if len(os.Args) != 3 {
		fmt.Fprintf(os.Stderr, "usage: %s <raw_models_dir> <output_file>\n", os.Args[0])
		os.Exit(2)
	}
	inDir := os.Args[1]
	outPath := os.Args[2]

	names := [4]string{
		"detect.prototxt",
		"detect.caffemodel",
		"sr.prototxt",
		"sr.caffemodel",
	}

	var plain bytes.Buffer
	zw, err := zlib.NewWriterLevel(&plain, zlib.BestCompression)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zlib writer: %v\n", err)
		os.Exit(1)
	}
	for _, name := range names {
		p := filepath.Join(inDir, name)
		data, err := os.ReadFile(p)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read %s: %v\n", p, err)
			os.Exit(1)
		}
		if err := binary.Write(zw, binary.BigEndian, uint32(len(data))); err != nil {
			fmt.Fprintf(os.Stderr, "write len: %v\n", err)
			os.Exit(1)
		}
		if _, err := zw.Write(data); err != nil {
			fmt.Fprintf(os.Stderr, "write data: %v\n", err)
			os.Exit(1)
		}
	}
	if err := zw.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "close zlib: %v\n", err)
		os.Exit(1)
	}

	key := deriveKey()
	block, err := aes.NewCipher(key[:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "aes cipher: %v\n", err)
		os.Exit(1)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gcm: %v\n", err)
		os.Exit(1)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		fmt.Fprintf(os.Stderr, "rand nonce: %v\n", err)
		os.Exit(1)
	}

	sealed := gcm.Seal(nonce, nonce, plain.Bytes(), []byte("micros-scan-qr-v1"))

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(outPath, sealed, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", outPath, err)
		os.Exit(1)
	}
	fmt.Printf("packed and encrypted models -> %s (%d bytes)\n", outPath, len(sealed))
}

func deriveKey() [32]byte {
	a := []byte{0x4d, 0x73, 0x21, 0x9a, 0x5c, 0x0e, 0x81, 0x3b, 0xf2, 0x64, 0x19, 0xd7, 0x48, 0xa3, 0x70, 0x2e}
	b := []byte{0x18, 0xc5, 0x6f, 0x33, 0x91, 0x4a, 0xe0, 0x7d, 0x22, 0x8b, 0x55, 0x0c, 0xfe, 0x41, 0x96, 0xb3}
	buf := make([]byte, 32)
	for i := 0; i < 16; i++ {
		buf[i] = a[i] ^ 0x5a
		buf[16+i] = b[i] ^ 0xa5
	}
	return sha256.Sum256(buf)
}
