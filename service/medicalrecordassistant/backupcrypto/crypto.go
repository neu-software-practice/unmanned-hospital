package backupcrypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

var (
	magic   = []byte("CABK1")
	ErrAuth = errors.New("backup authentication failed")
)

const (
	nonceSize = 12
	chunkSize = 64 * 1024
)

func Encrypt(dst io.Writer, src io.Reader, key []byte) error {
	aead, err := newAEAD(key)
	if err != nil {
		return err
	}
	baseNonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, baseNonce); err != nil {
		return err
	}
	if _, err := dst.Write(magic); err != nil {
		return err
	}
	if _, err := dst.Write(baseNonce); err != nil {
		return err
	}
	buffer := make([]byte, chunkSize)
	var sequence uint32
	for {
		count, readErr := src.Read(buffer)
		if count > 0 {
			plaintext := bytes.Clone(buffer[:count])
			nonce := chunkNonce(baseNonce, sequence)
			ciphertext := aead.Seal(nil, nonce, plaintext, magic)
			var length [4]byte
			binary.BigEndian.PutUint32(length[:], uint32(count))
			if _, err := dst.Write(length[:]); err != nil {
				return err
			}
			if _, err := dst.Write(ciphertext); err != nil {
				return err
			}
			sequence++
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

func Decrypt(dst io.Writer, src io.Reader, key []byte) error {
	aead, err := newAEAD(key)
	if err != nil {
		return err
	}
	header := make([]byte, len(magic)+nonceSize)
	if _, err := io.ReadFull(src, header); err != nil {
		return ErrAuth
	}
	if !bytes.Equal(header[:len(magic)], magic) {
		return fmt.Errorf("unsupported backup header")
	}
	baseNonce := header[len(magic):]
	var sequence uint32
	var length [4]byte
	for {
		_, err := io.ReadFull(src, length[:])
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return ErrAuth
		}
		count := int(binary.BigEndian.Uint32(length[:]))
		if count <= 0 || count > chunkSize {
			return ErrAuth
		}
		ciphertext := make([]byte, count+aead.Overhead())
		if _, err := io.ReadFull(src, ciphertext); err != nil {
			return ErrAuth
		}
		plaintext, err := aead.Open(nil, chunkNonce(baseNonce, sequence), ciphertext, magic)
		if err != nil {
			return ErrAuth
		}
		if _, err := dst.Write(plaintext); err != nil {
			return err
		}
		sequence++
	}
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("backup key must be exactly 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func chunkNonce(base []byte, sequence uint32) []byte {
	nonce := bytes.Clone(base)
	value := binary.BigEndian.Uint32(nonce[len(nonce)-4:])
	binary.BigEndian.PutUint32(nonce[len(nonce)-4:], value^sequence)
	return nonce
}
