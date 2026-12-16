package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync/atomic"
)

const encryptedPrefix = "enc:v1:"

// Cipher provides AES-256-GCM envelope encryption for stored upstream credentials.
// A zero or empty master key runs in passthrough mode for local compatibility.
type Cipher struct {
	aead cipher.AEAD
}

func NewCipher(masterKey string) *Cipher {
	key := parseMasterKey(strings.TrimSpace(masterKey))
	if key == nil {
		return &Cipher{}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return &Cipher{}
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return &Cipher{}
	}
	return &Cipher{aead: aead}
}

func parseMasterKey(raw string) []byte {
	if raw == "" {
		return nil
	}
	if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded
	}
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

func (c *Cipher) Enabled() bool {
	return c != nil && c.aead != nil
}

func (c *Cipher) Encrypt(plaintext string) (string, error) {
	if c == nil || c.aead == nil || plaintext == "" {
		return plaintext, nil
	}
	if strings.HasPrefix(plaintext, encryptedPrefix) {
		return plaintext, nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return encryptedPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func (c *Cipher) Decrypt(value string) (string, error) {
	if value == "" || !strings.HasPrefix(value, encryptedPrefix) {
		return value, nil
	}
	if c == nil || c.aead == nil {
		return "", errors.New("凭据已加密，但未配置 security.master-key")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, encryptedPrefix))
	if err != nil {
		return "", errors.New("已加密凭据格式无效")
	}
	ns := c.aead.NonceSize()
	if len(raw) < ns {
		return "", errors.New("已加密凭据数据损坏")
	}
	plain, err := c.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", errors.New("已加密凭据解密失败，请核对主密钥")
	}
	return string(plain), nil
}

var defaultCipher atomic.Pointer[Cipher]

func init() {
	defaultCipher.Store(&Cipher{})
}

func SetDefaultCipher(c *Cipher) {
	if c == nil {
		c = &Cipher{}
	}
	defaultCipher.Store(c)
}

func DefaultCipher() *Cipher {
	return defaultCipher.Load()
}
