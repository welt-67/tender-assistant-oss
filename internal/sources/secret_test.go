package sources

import (
	"bytes"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestSealerBindsSecretsToTenantAndSource(t *testing.T) {
	s, err := NewSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatal(err)
	}
	tenant, source := uuid.New(), uuid.New()
	sealed, err := s.Seal(tenant, source, map[string]string{"password": "geheim"})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("geheim")) {
		t.Fatal("plain text in sealed blob")
	}
	got, err := s.Open(tenant, source, sealed)
	if err != nil || got["password"] != "geheim" {
		t.Fatalf("open: %v %v", got, err)
	}
	if _, err := s.Open(uuid.New(), source, sealed); err == nil {
		t.Fatal("blob copied to another tenant must not open")
	}
	if _, err := s.Open(tenant, uuid.New(), sealed); err == nil {
		t.Fatal("blob copied to another source must not open")
	}
}

func TestSealerWithoutKey(t *testing.T) {
	s, err := NewSealer("")
	if err != nil || s != nil {
		t.Fatalf("no key: %v %v", s, err)
	}
	if _, err := s.Seal(uuid.New(), uuid.New(), map[string]string{"password": "x"}); !errors.Is(err, ErrNoKey) {
		t.Fatalf("seal without key: %v", err)
	}
	if blob, err := s.Seal(uuid.New(), uuid.New(), nil); err != nil || blob != nil {
		t.Fatalf("no secrets need no key: %v", err)
	}
	if _, err := NewSealer("c2hvcnQ="); err == nil {
		t.Fatal("short key must be refused")
	}
}

func TestKeyFromFileCreatesOnceAndReuses(t *testing.T) {
	path := t.TempDir() + "/keys/source.key"
	first, err := KeyFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := KeyFromFile(path)
	if err != nil || second != first {
		t.Fatalf("reuse: %q %q %v", first, second, err)
	}
	if _, err := NewSealer(first); err != nil {
		t.Fatalf("generated key unusable: %v", err)
	}
}
