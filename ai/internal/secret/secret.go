package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
)

var (
	ErrKeyRequired = errors.New("set AULA_AI_ENCRYPTION_KEY to store provider credentials")

	defaultKeyMu sync.RWMutex
	defaultKey   []byte
)

type Codec struct{ Key []byte }

func setDefaultKey(key []byte) {
	defaultKeyMu.Lock()
	defer defaultKeyMu.Unlock()
	if len(key) == 0 {
		defaultKey = nil
		return
	}
	defaultKey = append([]byte(nil), key...)
}

func defaultCodec() *Codec {
	if key := encryptionKey(); len(key) > 0 {
		return &Codec{Key: key}
	}
	defaultKeyMu.RLock()
	defer defaultKeyMu.RUnlock()
	if len(defaultKey) > 0 {
		return &Codec{Key: append([]byte(nil), defaultKey...)}
	}
	return &Codec{}
}

// Load uses an explicit environment key or creates a persistent project key.
func Load(root string) (*Codec, error) {
	if key := encryptionKey(); len(key) > 0 {
		setDefaultKey(key)
		return &Codec{Key: key}, nil
	}
	if root == "" {
		return &Codec{}, nil
	}
	dir := filepath.Join(root, "config")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	name := filepath.Join(dir, "ai.key")
	data, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		var file *os.File
		file, err = os.CreateTemp(dir, ".ai-key-*")
		if err != nil {
			return nil, err
		}
		defer os.Remove(file.Name())
		if _, err := file.Write(key); err != nil {
			file.Close()
			return nil, err
		}
		if err := file.Close(); err != nil {
			return nil, err
		}
		if err := os.Link(file.Name(), name); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		data, err = os.ReadFile(name)
	}
	if err != nil {
		return nil, err
	}
	if len(data) != 32 {
		return nil, errors.New("ai: project encryption key must contain 32 bytes")
	}
	setDefaultKey(data)
	return &Codec{Key: data}, nil
}

func Encrypt(value string) (string, error) { return defaultCodec().Encrypt(value) }
func (codec *Codec) Encrypt(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	key := codec.Key
	if len(key) == 0 {
		return "", ErrKeyRequired
	}
	block, err := aes.NewCipher(key)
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
	sealed := gcm.Seal(nonce, nonce, []byte(value), nil)
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}
func Decrypt(value string) (string, error) { return defaultCodec().Decrypt(value) }
func (codec *Codec) Decrypt(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	key := codec.Key
	if len(key) == 0 {
		return "", ErrKeyRequired
	}
	sealed, err := base64.RawStdEncoding.DecodeString(value)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(sealed) < gcm.NonceSize() {
		return "", errors.New("encrypted provider credential is invalid")
	}
	nonce, ciphertext := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	return string(plaintext), err
}
func encryptionKey() []byte {
	value := os.Getenv("AULA_AI_ENCRYPTION_KEY")
	if value == "" {
		return nil
	}
	key := sha256.Sum256([]byte(value))
	return key[:]
}
