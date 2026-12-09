package service

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
)

const (
	apiKeyPrefix    = "ak_"
	apiSecretPrefix = "sk_"
)

// GenerateAPIAppCredentials generates a new app key and secret pair.
func GenerateAPIAppCredentials() (appKey, plainSecret string, err error) {
	var keyBytes [12]byte
	if _, err = rand.Read(keyBytes[:]); err != nil {
		return "", "", err
	}
	appKey = apiKeyPrefix + hex.EncodeToString(keyBytes[:])

	plainSecret, err = GenerateAPISecret()
	if err != nil {
		return "", "", err
	}
	return appKey, plainSecret, nil
}

// GenerateAPISecret generates a new random API app secret.
func GenerateAPISecret() (string, error) {
	var secBytes [24]byte
	if _, err := rand.Read(secBytes[:]); err != nil {
		return "", err
	}
	return apiSecretPrefix + hex.EncodeToString(secBytes[:]), nil
}

func MaskSecret(plain string) string {
	plain = strings.TrimSpace(plain)
	if len(plain) <= 10 {
		return "********"
	}
	return plain[:6] + "..." + plain[len(plain)-4:]
}
