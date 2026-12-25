package crypto

import (
	"bytes"
	"strings"
	"testing"
)

func TestAESGCMCipherRoundTrip(t *testing.T) {
	c, err := NewAESGCMCipherFromPassphrase("test-master-secret-key")
	if err != nil {
		t.Fatalf("NewAESGCMCipherFromPassphrase failed: %v", err)
	}

	plain := []byte("postgres://readonly:super-secret@10.0.0.5:5432/prod")
	enc1, err := c.Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	enc2, err := c.Encrypt(plain)
	if err != nil {
		t.Fatalf("second Encrypt failed: %v", err)
	}
	if enc1 == enc2 {
		t.Fatalf("expected randomized nonce so ciphertexts differ")
	}
	if !strings.HasPrefix(enc1, "v1:") {
		t.Fatalf("expected v1: prefix, got %q", enc1)
	}

	got, err := c.Decrypt(enc1)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round-trip mismatch: got %q, want %q", got, plain)
	}
}

func TestAESGCMCipherTamperAndWrongKey(t *testing.T) {
	c1, _ := NewAESGCMCipherFromPassphrase("key-one")
	c2, _ := NewAESGCMCipherFromPassphrase("key-two")

	enc, err := c1.Encrypt([]byte("api-token-123"))
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if _, err := c2.Decrypt(enc); err == nil {
		t.Fatalf("expected error decrypting with wrong key")
	}

	tampered := enc[:len(enc)-2] + "AA"
	if tampered == enc {
		tampered = enc[:len(enc)-2] + "BB"
	}
	if _, err := c1.Decrypt(tampered); err == nil {
		t.Fatalf("expected error decrypting tampered ciphertext")
	}
}

func TestAESGCMCipherMapRoundTrip(t *testing.T) {
	c, _ := NewAESGCMCipherFromPassphrase("map-key")
	in := map[string]string{
		"password": "p@ssword!",
		"api_key":  "sk_live_999",
	}
	enc, err := c.EncryptMap(in)
	if err != nil {
		t.Fatalf("EncryptMap failed: %v", err)
	}
	out, err := c.DecryptMap(enc)
	if err != nil {
		t.Fatalf("DecryptMap failed: %v", err)
	}
	if len(out) != len(in) || out["password"] != in["password"] || out["api_key"] != in["api_key"] {
		t.Fatalf("map mismatch: got %#v, want %#v", out, in)
	}
}
