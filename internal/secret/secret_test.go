package secret

import (
	"bytes"
	"testing"
)

func TestSealOpen(t *testing.T) {
	pub, priv, err := GenerateKeys()
	if err != nil {
		t.Fatal(err)
	}
	s, _ := NewSealer(pub)
	o, _ := NewOpener(priv)
	c, err := s.Seal(7, "token-abc")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(c, []byte("token-abc")) {
		t.Fatal("密文含明文")
	}
	if got, err := o.Open(7, c); err != nil || got != "token-abc" {
		t.Fatalf("Open = %q, %v", got, err)
	}
	if _, err := o.Open(8, c); err == nil {
		t.Fatal("換使用者不應能解密")
	}
	// API 只有公鑰：拿公鑰當私鑰解不開
	wrong, _ := NewOpener(pub)
	if _, err := wrong.Open(7, c); err == nil {
		t.Fatal("公鑰不應能解密")
	}
}
