package connectors

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func init() {
	Register(Plugin{
		Kind: "s3",
		Fields: []Field{
			{Key: "endpoint", Required: true, Example: "https://s3.eu-central-1.amazonaws.com"},
			{Key: "region", Example: "eu-central-1"},
			{Key: "bucket", Required: true, Example: "firmen-dokumente"},
			{Key: "prefix", Example: "Nachweise/"},
			{Key: "accessKeyId", Required: true},
			{Key: "secretAccessKey", Secret: true, Required: true},
		},
		New: newS3,
	})
}

type s3Source struct {
	client *minio.Client
	bucket string
	prefix string
}

func newS3(_ context.Context, cfg Config) (Connector, error) {
	endpoint := cfg.Get("endpoint")
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("s3: bad endpoint %q", cfg.Get("endpoint"))
	}
	if u.Scheme == "http" && !cfg.AllowPrivate {
		return nil, fmt.Errorf("s3: endpoint must use https")
	}
	client, err := minio.New(u.Host, &minio.Options{
		Creds:     credentials.NewStaticV4(cfg.Get("accessKeyId"), cfg.Get("secretAccessKey"), ""),
		Secure:    u.Scheme == "https",
		Region:    cfg.Get("region"),
		Transport: httpClient(cfg.AllowPrivate).Transport,
	})
	if err != nil {
		return nil, fmt.Errorf("s3: %w", err)
	}
	prefix := cleanPrefix(cfg.Get("prefix"))
	if prefix != "" {
		prefix += "/"
	}
	return &s3Source{client: client, bucket: cfg.Get("bucket"), prefix: prefix}, nil
}

func (s *s3Source) Check(ctx context.Context) error {
	for obj := range s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: s.prefix, Recursive: true, MaxKeys: 1}) {
		if obj.Err != nil {
			return fmt.Errorf("s3: %w", obj.Err)
		}
		break
	}
	return nil
}

func (s *s3Source) Walk(ctx context.Context, visit func(Item) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for obj := range s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: s.prefix, Recursive: true}) {
		if obj.Err != nil {
			return fmt.Errorf("s3: %w", obj.Err)
		}
		if strings.HasSuffix(obj.Key, "/") {
			continue
		}
		version := obj.ETag
		if version == "" {
			version = strconv.FormatInt(obj.LastModified.UnixNano(), 10) + "-" + strconv.FormatInt(obj.Size, 10)
		}
		if err := visit(Item{Path: obj.Key, Size: obj.Size, Version: version, ModTime: obj.LastModified}); err != nil {
			return err
		}
	}
	return nil
}

func (s *s3Source) Open(ctx context.Context, path string) (io.ReadCloser, error) {
	obj, err := s.client.GetObject(ctx, s.bucket, path, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("s3: %w", err)
	}
	return obj, nil
}

func (s *s3Source) Close() error { return nil }
