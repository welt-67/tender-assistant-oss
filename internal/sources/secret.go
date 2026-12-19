package sources

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

var ErrNoKey = errors.New("sources: SOURCE_SECRET_KEY is not set")

type Sealer struct{ aead cipher.AEAD }

func NewSealer(keyBase64 string) (*Sealer, error) {
	if keyBase64 == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(keyBase64)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("sources: SOURCE_SECRET_KEY must be 32 bytes, base64")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead}, nil
}

func binding(tenantID, sourceID uuid.UUID) []byte {
	return append(tenantID[:], sourceID[:]...)
}

func (s *Sealer) Seal(tenantID, sourceID uuid.UUID, secrets map[string]string) ([]byte, error) {
	if len(secrets) == 0 {
		return nil, nil
	}
	if s == nil {
		return nil, ErrNoKey
	}
	plain, err := json.Marshal(secrets)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return s.aead.Seal(nonce, nonce, plain, binding(tenantID, sourceID)), nil
}

func (s *Sealer) Open(tenantID, sourceID uuid.UUID, sealed []byte) (map[string]string, error) {
	out := map[string]string{}
	if len(sealed) == 0 {
		return out, nil
	}
	if s == nil {
		return nil, ErrNoKey
	}
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("sources: sealed secret too short")
	}
	plain, err := s.aead.Open(nil, sealed[:n], sealed[n:], binding(tenantID, sourceID))
	if err != nil {
		return nil, fmt.Errorf("sources: cannot decrypt secrets: %w", err)
	}
	return out, json.Unmarshal(plain, &out)
}

func KeyFromFile(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil {
		return strings.TrimSpace(string(b)), nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	encoded := base64.StdEncoding.EncodeToString(key)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return KeyFromFile(path)
	}
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(encoded); err != nil {
		f.Close()
		return "", err
	}
	return encoded, f.Close()
}
