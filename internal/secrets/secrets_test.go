package secrets

import (
	"encoding/base64"
	"testing"
)

func testCipher(t *testing.T) *Cipher {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	t.Setenv("KB_SECRET_KEY", base64.StdEncoding.EncodeToString(key))
	c, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if c == nil {
		t.Fatal("expected a cipher")
	}
	return c
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	c := testCipher(t)
	blob, err := c.Encrypt("ghp_example-token")
	if err != nil {
		t.Fatal(err)
	}
	// Encrypting twice must not reuse a nonce.
	blob2, err := c.Encrypt("ghp_example-token")
	if err != nil {
		t.Fatal(err)
	}
	if string(blob) == string(blob2) {
		t.Fatal("ciphertexts must differ across encryptions (random nonce)")
	}
	plain, err := c.Decrypt(blob)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "ghp_example-token" {
		t.Fatalf("round trip mismatch: %q", plain)
	}
}

func TestDecryptWithWrongKeyFails(t *testing.T) {
	c := testCipher(t)
	blob, err := c.Encrypt("secret")
	if err != nil {
		t.Fatal(err)
	}
	other := make([]byte, 32)
	c2 := &Cipher{key: other}
	if _, err := c2.Decrypt(blob); err == nil {
		t.Fatal("decrypt with the wrong key must fail")
	}
}

func TestFromEnvDisabledAndInvalid(t *testing.T) {
	t.Setenv("KB_SECRET_KEY", "")
	c, err := FromEnv()
	if err != nil || c != nil {
		t.Fatalf("unset key must yield (nil, nil), got %v, %v", c, err)
	}
	t.Setenv("KB_SECRET_KEY", "not-base64!!")
	if _, err := FromEnv(); err == nil {
		t.Fatal("invalid base64 must error")
	}
	t.Setenv("KB_SECRET_KEY", base64.StdEncoding.EncodeToString([]byte("short")))
	if _, err := FromEnv(); err == nil {
		t.Fatal("wrong key length must error")
	}
}

func TestEncryptRejectsEmpty(t *testing.T) {
	c := testCipher(t)
	if _, err := c.Encrypt("  "); err == nil {
		t.Fatal("empty secret must be rejected")
	}
	var nilCipher *Cipher
	if _, err := nilCipher.Encrypt("x"); err == nil {
		t.Fatal("disabled cipher must reject encrypt")
	}
	if _, err := nilCipher.Decrypt([]byte("x")); err == nil {
		t.Fatal("disabled cipher must reject decrypt")
	}
}
