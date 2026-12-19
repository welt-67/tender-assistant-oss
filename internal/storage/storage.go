package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

type FS struct{ Dir string }

func (f FS) Put(tenantID uuid.UUID, data []byte) (ref, sum string, err error) {
	h := sha256.Sum256(data)
	sum = hex.EncodeToString(h[:])
	ref = filepath.Join(tenantID.String(), sum)
	path := filepath.Join(f.Dir, ref)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return "", "", fmt.Errorf("storage: %w", err)
	}
	if err := os.WriteFile(path, data, 0o640); err != nil {
		return "", "", fmt.Errorf("storage: %w", err)
	}
	return ref, sum, nil
}

func (f FS) Get(ref string) ([]byte, error) {
	if !filepath.IsLocal(ref) {
		return nil, fmt.Errorf("storage: bad ref")
	}
	return os.ReadFile(filepath.Join(f.Dir, ref))
}
