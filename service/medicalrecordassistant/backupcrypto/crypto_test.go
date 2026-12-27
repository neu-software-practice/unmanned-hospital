package backupcrypto

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"
)

func TestEncryptDecryptRoundTripAndRejectTampering(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	plaintext := bytes.Repeat([]byte("patient-record-backup\n"), 10000)
	var encrypted bytes.Buffer
	if err := Encrypt(&encrypted, bytes.NewReader(plaintext), key); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encrypted.Bytes(), []byte("patient-record-backup")) {
		t.Fatal("encrypted backup contains plaintext")
	}
	var decrypted bytes.Buffer
	if err := Decrypt(&decrypted, bytes.NewReader(encrypted.Bytes()), key); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decrypted.Bytes(), plaintext) {
		t.Fatal("decrypted backup differs from plaintext")
	}
	tampered := bytes.Clone(encrypted.Bytes())
	tampered[len(tampered)-1] ^= 0xff
	var sink bytes.Buffer
	if err := Decrypt(&sink, bytes.NewReader(tampered), key); !errors.Is(err, ErrAuth) {
		t.Fatalf("tampered backup error=%v", err)
	}
}
