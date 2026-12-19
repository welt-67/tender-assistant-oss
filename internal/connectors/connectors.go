package connectors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

type Item struct {
	Path    string
	Size    int64
	Version string
	ModTime time.Time
}

type Connector interface {
	Check(ctx context.Context) error
	Walk(ctx context.Context, visit func(Item) error) error
	Open(ctx context.Context, path string) (io.ReadCloser, error)
	Close() error
}

type Field struct {
	Key      string
	Secret   bool
	Required bool
	Example  string
}

type Config struct {
	Settings     map[string]string
	Secrets      map[string]string
	AllowPrivate bool
}

func (c Config) Get(key string) string {
	if v, ok := c.Secrets[key]; ok {
		return v
	}
	return strings.TrimSpace(c.Settings[key])
}

type Plugin struct {
	Kind   string
	Fields []Field
	New    func(ctx context.Context, cfg Config) (Connector, error)
}

var (
	mu       sync.RWMutex
	registry = map[string]Plugin{}
)

func Register(p Plugin) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := registry[p.Kind]; dup {
		panic("connectors: duplicate plugin " + p.Kind)
	}
	registry[p.Kind] = p
}

func Plugins() []Plugin {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Plugin, 0, len(registry))
	for _, p := range registry {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}

func Lookup(kind string) (Plugin, bool) {
	mu.RLock()
	defer mu.RUnlock()
	p, ok := registry[kind]
	return p, ok
}

var (
	ErrUnknownKind = errors.New("connectors: unknown kind")
	ErrMissing     = errors.New("connectors: required field missing")
)

type MissingFieldError struct{ Field string }

func (e MissingFieldError) Error() string { return "connectors: required field missing: " + e.Field }
func (e MissingFieldError) Unwrap() error { return ErrMissing }

func Validate(kind string, cfg Config) (Plugin, error) {
	p, ok := Lookup(kind)
	if !ok {
		return p, fmt.Errorf("%w: %s", ErrUnknownKind, kind)
	}
	for _, f := range p.Fields {
		if f.Required && cfg.Get(f.Key) == "" {
			return p, MissingFieldError{f.Key}
		}
	}
	return p, nil
}

func Open(ctx context.Context, kind string, cfg Config) (Connector, error) {
	p, err := Validate(kind, cfg)
	if err != nil {
		return nil, err
	}
	return p.New(ctx, cfg)
}

func Split(settings map[string]string, fields []Field) (plain, secret map[string]string) {
	plain, secret = map[string]string{}, map[string]string{}
	known := map[string]Field{}
	for _, f := range fields {
		known[f.Key] = f
	}
	for k, v := range settings {
		f, ok := known[k]
		switch {
		case !ok:
		case f.Secret:
			secret[k] = v
		default:
			plain[k] = strings.TrimSpace(v)
		}
	}
	return plain, secret
}

func cleanPrefix(p string) string {
	p = strings.Trim(strings.ReplaceAll(p, `\`, "/"), "/ ")
	if p == "." {
		return ""
	}
	return p
}
