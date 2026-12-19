package connectors

import (
	"context"
	"fmt"
	"io"
	"net"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/kha7iq/go-nfs-client/nfs4"
)

func init() {
	Register(Plugin{
		Kind: "nfs",
		Fields: []Field{
			{Key: "host", Required: true, Example: "nas.firma.de"},
			{Key: "port", Example: "2049"},
			{Key: "export", Required: true, Example: "/dokumente"},
			{Key: "folder", Example: "Nachweise"},
			{Key: "uid", Example: "1000"},
			{Key: "gid", Example: "1000"},
		},
		New: newNFS,
	})
}

type nfsSource struct {
	mu     sync.Mutex
	client *nfs4.NfsClient
	root   string
}

func uint32Field(cfg Config, key string, fallback uint32) (uint32, error) {
	v := cfg.Get(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("nfs: bad %s %q", key, v)
	}
	return uint32(n), nil
}

func newNFS(ctx context.Context, cfg Config) (Connector, error) {
	port := cfg.Get("port")
	if port == "" {
		port = "2049"
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("nfs: bad port %q", port)
	}
	uid, err := uint32Field(cfg, "uid", 65534)
	if err != nil {
		return nil, err
	}
	gid, err := uint32Field(cfg, "gid", 65534)
	if err != nil {
		return nil, err
	}
	conn, err := dial(ctx, cfg.AllowPrivate, net.JoinHostPort(cfg.Get("host"), port))
	if err != nil {
		return nil, fmt.Errorf("nfs: %w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	client, err := nfs4.NewNfsClientWithConn(conn, nfs4.AuthParams{Uid: uid, Gid: gid, MachineName: "tender-assistant"})
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("nfs: %w", err)
	}
	_ = conn.SetDeadline(timeZero)
	root := "/" + strings.Trim(path.Join(cleanPrefix(cfg.Get("export")), cleanPrefix(cfg.Get("folder"))), "/")
	return &nfsSource{client: client, root: root}, nil
}

func (s *nfsSource) Check(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := s.client.GetFileInfo(s.root)
	if err != nil {
		return fmt.Errorf("nfs: %w", err)
	}
	if !info.IsDir {
		return fmt.Errorf("nfs: %s is not a folder", s.root)
	}
	return nil
}

func (s *nfsSource) Walk(ctx context.Context, visit func(Item) error) error {
	return s.walk(ctx, "", visit)
}

func (s *nfsSource) walk(ctx context.Context, rel string, visit func(Item) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	entries, err := s.client.GetFileList(path.Join(s.root, rel))
	s.mu.Unlock()
	if err != nil {
		return fmt.Errorf("nfs: %w", err)
	}
	for _, e := range entries {
		p := strings.TrimPrefix(path.Join(rel, e.Name), "/")
		if e.IsDir {
			if err := s.walk(ctx, p, visit); err != nil {
				return err
			}
			continue
		}
		err := visit(Item{Path: p, Size: int64(e.Size), ModTime: e.Mtime,
			Version: strconv.FormatInt(e.Mtime.UnixNano(), 10) + "-" + strconv.FormatUint(e.Size, 10)})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *nfsSource) Open(ctx context.Context, p string) (io.ReadCloser, error) {
	if strings.Contains("/"+p+"/", "/../") {
		return nil, fmt.Errorf("nfs: bad path %q", p)
	}
	pr, pw := io.Pipe()
	go func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, err := s.client.ReadFileAll(path.Join(s.root, p), pw)
		if err == nil {
			err = ctx.Err()
		}
		pw.CloseWithError(err)
	}()
	return pr, nil
}

func (s *nfsSource) Close() error {
	s.client.Close()
	return nil
}
