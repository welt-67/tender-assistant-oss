package parser

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/welt-67/tender-assistant/internal/extract"
)

var ErrUnsupported = fmt.Errorf("parser: unsupported file type")

type Client struct {
	SidecarURL string
	HTTP       *http.Client
}

func Supported(filename string) bool {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".pdf", ".docx", ".txt", ".md":
		return true
	}
	return false
}

func (c Client) Parse(ctx context.Context, filename string, data []byte) ([]extract.Page, error) {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".txt", ".md":
		return splitText(string(data)), nil
	case ".pdf", ".docx":
		return c.sidecar(ctx, filename, data)
	}
	return nil, ErrUnsupported
}

// splitText treats form feeds as page breaks, the same convention pdftotext uses.
func splitText(s string) []extract.Page {
	parts := strings.Split(s, "\f")
	pages := make([]extract.Page, 0, len(parts))
	for i, p := range parts {
		if strings.TrimSpace(p) == "" && i == len(parts)-1 && i > 0 {
			continue
		}
		pages = append(pages, extract.Page{Number: i + 1, Text: p})
	}
	return pages
}

func (c Client) sidecar(ctx context.Context, filename string, data []byte) ([]extract.Page, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filepath.Base(filename))
	if err != nil {
		return nil, err
	}
	if _, err := fw.Write(data); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.SidecarURL+"/parse", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Minute}
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("parser sidecar: %w", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 50<<20))
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("parser sidecar: status %d: %.200s", res.StatusCode, raw)
	}
	var out struct {
		Pages []extract.Page `json:"pages"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parser sidecar: %w", err)
	}
	return out.Pages, nil
}
