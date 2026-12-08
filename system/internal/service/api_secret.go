package service

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	apiKeyPrefix    = "ak_"
	apiSecretPrefix = "sk_"
)

// SecretCodec encrypts and decrypts stored API app secrets using AES-256-GCM.
type SecretCodec struct {
	key []byte
}

// LoadSecretCodec loads a 32-byte key from AULA_SYSTEM_ENCRYPTION_KEY / AULA_SECRET_KEY,
// or persists/loads <root>/config/system.key, falling back to an ephemeral key in memory-only tests.
func LoadSecretCodec(root string) (*SecretCodec, error) {
	for _, env := range []string{"AULA_SYSTEM_ENCRYPTION_KEY", "AULA_SECRET_KEY"} {
		if raw := strings.TrimSpace(os.Getenv(env)); raw != "" {
			sum := sha256.Sum256([]byte(raw))
			return &SecretCodec{key: sum[:]}, nil
		}
	}
	if strings.TrimSpace(root) == "" {
		ephemeral := make([]byte, 32)
		if _, err := rand.Read(ephemeral); err != nil {
			return nil, err
		}
		return &SecretCodec{key: ephemeral}, nil
	}
	dir := filepath.Join(root, "config")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	name := filepath.Join(dir, "system.key")
	data, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		tmp, err := os.CreateTemp(dir, ".system-key-*")
		if err != nil {
			return nil, err
		}
		defer os.Remove(tmp.Name())
		if _, err := tmp.Write(key); err != nil {
			tmp.Close()
			return nil, err
		}
		if err := tmp.Close(); err != nil {
			return nil, err
		}
		_ = os.Chmod(tmp.Name(), 0o600)
		if err := os.Link(tmp.Name(), name); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		data, err = os.ReadFile(name)
	}
	if err != nil {
		return nil, err
	}
	if len(data) != 32 {
		sum := sha256.Sum256(data)
		return &SecretCodec{key: sum[:]}, nil
	}
	return &SecretCodec{key: data}, nil
}

func (c *SecretCodec) Encrypt(plain string) (string, error) {
	if c == nil || len(c.key) != 32 {
		return "", errors.New("system: secret codec is not initialized")
	}
	block, err := aes.NewCipher(c.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

func (c *SecretCodec) Decrypt(ciphertext string) (string, error) {
	if strings.TrimSpace(ciphertext) == "" {
		return "", nil
	}
	if c == nil || len(c.key) != 32 {
		return "", errors.New("system: secret codec is not initialized")
	}
	encoded := strings.TrimPrefix(ciphertext, "v1:")
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(c.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("system: invalid ciphertext")
	}
	nonce, body := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func GenerateAPIAppCredentials(codec *SecretCodec) (appKey, plainSecret, ciphertext string, err error) {
	var keyBytes [12]byte
	if _, err = rand.Read(keyBytes[:]); err != nil {
		return "", "", "", err
	}
	appKey = apiKeyPrefix + hex.EncodeToString(keyBytes[:])

	plainSecret, ciphertext, err = GenerateAPISecret(codec)
	if err != nil {
		return "", "", "", err
	}
	return appKey, plainSecret, ciphertext, nil
}

func GenerateAPISecret(codec *SecretCodec) (plainSecret, ciphertext string, err error) {
	var secBytes [24]byte
	if _, err = rand.Read(secBytes[:]); err != nil {
		return "", "", err
	}
	plainSecret = apiSecretPrefix + hex.EncodeToString(secBytes[:])
	ciphertext, err = codec.Encrypt(plainSecret)
	if err != nil {
		return "", "", err
	}
	return plainSecret, ciphertext, nil
}

func MaskSecret(plain string) string {
	plain = strings.TrimSpace(plain)
	if len(plain) <= 10 {
		return "********"
	}
	return plain[:6] + "..." + plain[len(plain)-4:]
}
