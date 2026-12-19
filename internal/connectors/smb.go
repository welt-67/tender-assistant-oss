package connectors

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net"
	"path"
	"strconv"

	"github.com/cloudsoda/go-smb2"
)

func init() {
	Register(Plugin{
		Kind: "smb",
		Fields: []Field{
			{Key: "host", Required: true, Example: "nas.firma.de"},
			{Key: "port", Example: "445"},
			{Key: "share", Required: true, Example: "Dokumente"},
			{Key: "folder", Example: "Nachweise"},
			{Key: "domain", Example: "FIRMA"},
			{Key: "username", Required: true},
			{Key: "password", Secret: true, Required: true},
		},
		New: newSMB,
	})
}

type smbSource struct {
	session *smb2.Session
	share   *smb2.Share
	root    string
}

func newSMB(ctx context.Context, cfg Config) (Connector, error) {
	port := cfg.Get("port")
	if port == "" {
		port = "445"
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("smb: bad port %q", port)
	}
	host := cfg.Get("host")
	address := net.JoinHostPort(host, port)
	conn, err := dial(ctx, cfg.AllowPrivate, address)
	if err != nil {
		return nil, fmt.Errorf("smb: %w", err)
	}
	d := &smb2.Dialer{Initiator: &smb2.NTLMInitiator{User: cfg.Get("username"), Password: cfg.Get("password"), Domain: cfg.Get("domain")}}
	session, err := d.DialConn(ctx, conn, address)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("smb: %w", err)
	}
	share, err := session.WithContext(ctx).Mount(`\\` + host + `\` + cfg.Get("share"))
	if err != nil {
		_ = session.Logoff()
		return nil, fmt.Errorf("smb: %w", err)
	}
	root := cleanPrefix(cfg.Get("folder"))
	if root == "" {
		root = "."
	}
	return &smbSource{session: session, share: share, root: root}, nil
}

func (s *smbSource) Check(ctx context.Context) error {
	_, err := s.share.WithContext(ctx).Stat(s.root)
	if err != nil {
		return fmt.Errorf("smb: %w", err)
	}
	return nil
}

func (s *smbSource) Walk(ctx context.Context, visit func(Item) error) error {
	fsys := s.share.WithContext(ctx).DirFS(s.root)
	return fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("smb: %w", err)
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("smb: %w", err)
		}
		return visit(Item{Path: p, Size: info.Size(), ModTime: info.ModTime(),
			Version: strconv.FormatInt(info.ModTime().UnixNano(), 10) + "-" + strconv.FormatInt(info.Size(), 10)})
	})
}

func (s *smbSource) Open(ctx context.Context, p string) (io.ReadCloser, error) {
	if !fs.ValidPath(p) {
		return nil, fmt.Errorf("smb: bad path %q", p)
	}
	f, err := s.share.WithContext(ctx).Open(path.Join(s.root, p))
	if err != nil {
		return nil, fmt.Errorf("smb: %w", err)
	}
	return f, nil
}

func (s *smbSource) Close() error {
	_ = s.share.Umount()
	return s.session.Logoff()
}
