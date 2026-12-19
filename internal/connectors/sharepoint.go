package connectors

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

var (
	graphBase = "https://graph.microsoft.com/v1.0"
	loginBase = "https://login.microsoftonline.com"
)

func init() {
	Register(Plugin{
		Kind: "sharepoint",
		Fields: []Field{
			{Key: "siteUrl", Required: true, Example: "https://firma.sharepoint.com/sites/Ausschreibungen"},
			{Key: "library", Example: "Dokumente"},
			{Key: "folder", Example: "Nachweise"},
			{Key: "tenantId", Required: true, Example: "00000000-0000-0000-0000-000000000000"},
			{Key: "clientId", Required: true},
			{Key: "clientSecret", Secret: true, Required: true},
		},
		New: newSharePoint,
	})
}

type sharePoint struct {
	http    *http.Client
	driveID string
	folder  string
}

type driveItem struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Size         int64     `json:"size"`
	ETag         string    `json:"eTag"`
	CTag         string    `json:"cTag"`
	LastModified time.Time `json:"lastModifiedDateTime"`
	Folder       *struct{} `json:"folder"`
	File         *struct{} `json:"file"`
}

func newSharePoint(ctx context.Context, cfg Config) (Connector, error) {
	site, err := url.Parse(cfg.Get("siteUrl"))
	if err != nil || site.Scheme != "https" || site.Host == "" {
		return nil, fmt.Errorf("sharepoint: bad site URL %q", cfg.Get("siteUrl"))
	}
	if !cfg.AllowPrivate && !strings.HasSuffix(strings.ToLower(site.Hostname()), ".sharepoint.com") {
		return nil, fmt.Errorf("sharepoint: site URL must be on sharepoint.com")
	}
	base := httpClient(cfg.AllowPrivate)
	cc := clientcredentials.Config{
		ClientID: cfg.Get("clientId"), ClientSecret: cfg.Get("clientSecret"),
		TokenURL: loginBase + "/" + url.PathEscape(cfg.Get("tenantId")) + "/oauth2/v2.0/token",
		Scopes:   []string{"https://graph.microsoft.com/.default"},
	}
	client := cc.Client(context.WithValue(context.Background(), oauth2.HTTPClient, base))
	client.Timeout = base.Timeout
	sp := &sharePoint{http: client, folder: cleanPrefix(cfg.Get("folder"))}

	var s struct {
		ID string `json:"id"`
	}
	sitePath := strings.TrimSuffix(site.EscapedPath(), "/")
	if err := sp.get(ctx, graphBase+"/sites/"+site.Host+":"+sitePath, &s); err != nil {
		return nil, err
	}
	library := cfg.Get("library")
	if library == "" {
		var d struct {
			ID string `json:"id"`
		}
		if err := sp.get(ctx, graphBase+"/sites/"+s.ID+"/drive", &d); err != nil {
			return nil, err
		}
		sp.driveID = d.ID
		return sp, nil
	}
	var drives struct {
		Value []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"value"`
	}
	if err := sp.get(ctx, graphBase+"/sites/"+s.ID+"/drives", &drives); err != nil {
		return nil, err
	}
	for _, d := range drives.Value {
		if strings.EqualFold(d.Name, library) {
			sp.driveID = d.ID
			return sp, nil
		}
	}
	return nil, fmt.Errorf("sharepoint: library %q not found", library)
}

func (s *sharePoint) get(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("sharepoint: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e)
		return fmt.Errorf("sharepoint: %s %s %s", resp.Status, e.Error.Code, e.Error.Message)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (s *sharePoint) itemURL(p string) string {
	full := strings.Trim(s.folder+"/"+p, "/")
	if full == "" {
		return graphBase + "/drives/" + s.driveID + "/root"
	}
	parts := strings.Split(full, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return graphBase + "/drives/" + s.driveID + "/root:/" + strings.Join(parts, "/") + ":"
}

func (s *sharePoint) Check(ctx context.Context) error {
	var it driveItem
	if err := s.get(ctx, s.itemURL(""), &it); err != nil {
		return err
	}
	if it.Folder == nil {
		return fmt.Errorf("sharepoint: %q is not a folder", s.folder)
	}
	return nil
}

func (s *sharePoint) Walk(ctx context.Context, visit func(Item) error) error {
	var root driveItem
	if err := s.get(ctx, s.itemURL(""), &root); err != nil {
		return err
	}
	return s.walk(ctx, root.ID, "", visit)
}

func (s *sharePoint) walk(ctx context.Context, id, prefix string, visit func(Item) error) error {
	next := graphBase + "/drives/" + s.driveID + "/items/" + url.PathEscape(id) + "/children?$top=200"
	for next != "" {
		var page struct {
			Value    []driveItem `json:"value"`
			NextLink string      `json:"@odata.nextLink"`
		}
		if err := s.get(ctx, next, &page); err != nil {
			return err
		}
		for _, it := range page.Value {
			p := strings.TrimPrefix(prefix+"/"+it.Name, "/")
			switch {
			case it.Folder != nil:
				if err := s.walk(ctx, it.ID, p, visit); err != nil {
					return err
				}
			case it.File != nil:
				version := it.CTag
				if version == "" {
					version = it.ETag
				}
				if err := visit(Item{Path: p, Size: it.Size, Version: version, ModTime: it.LastModified}); err != nil {
					return err
				}
			}
		}
		next = page.NextLink
		if next != "" && !strings.HasPrefix(next, graphBase+"/") {
			return fmt.Errorf("sharepoint: unexpected next link host")
		}
	}
	return nil
}

func (s *sharePoint) Open(ctx context.Context, p string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.itemURL(p)+"/content", nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sharepoint: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("sharepoint: download %s", resp.Status)
	}
	return resp.Body, nil
}

func (s *sharePoint) Close() error { return nil }
