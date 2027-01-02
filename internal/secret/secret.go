// Package secret 以公鑰加密總部權杖。API 只有公鑰，只有 worker 持有私鑰能解密。
package secret

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"

	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/nacl/box"
)

var ErrDecrypt = errors.New("無法解密權杖")

func decodeKey(s string) (*[32]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) != 32 {
		return nil, fmt.Errorf("金鑰必須是 32 位元組的 base64")
	}
	var k [32]byte
	copy(k[:], raw)
	return &k, nil
}

// GenerateKeys 回傳 base64 的公鑰與私鑰。
func GenerateKeys() (public, private string, err error) {
	pub, priv, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(pub[:]), base64.StdEncoding.EncodeToString(priv[:]), nil
}

type Sealer struct{ public *[32]byte }

func NewSealer(public string) (*Sealer, error) {
	k, err := decodeKey(public)
	if err != nil {
		return nil, err
	}
	return &Sealer{k}, nil
}

// Seal 把權杖與使用者 ID 綁在一起加密，密文搬到別人名下無法使用。
func (s *Sealer) Seal(userID int64, token string) ([]byte, error) {
	plain := binary.BigEndian.AppendUint64(nil, uint64(userID))
	return box.SealAnonymous(nil, append(plain, token...), s.public, rand.Reader)
}

type Opener struct{ public, private *[32]byte }

func NewOpener(private string) (*Opener, error) {
	priv, err := decodeKey(private)
	if err != nil {
		return nil, err
	}
	raw, err := curve25519.X25519(priv[:], curve25519.Basepoint)
	if err != nil {
		return nil, err
	}
	var pub [32]byte
	copy(pub[:], raw)
	return &Opener{&pub, priv}, nil
}

func (o *Opener) Open(userID int64, ciphertext []byte) (string, error) {
	plain, ok := box.OpenAnonymous(nil, ciphertext, o.public, o.private)
	if !ok || len(plain) < 8 || binary.BigEndian.Uint64(plain) != uint64(userID) {
		return "", ErrDecrypt
	}
	return string(plain[8:]), nil
}
