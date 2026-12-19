package ingest

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// NRWSource is one vergabe.NRW marketplace export. The six exports are listed in the open.nrw dataset
// "Ausschreibungen des Vergabemarktplatzes NRW" (publisher: Ministerium der Finanzen NRW), licence
// Datenlizenz Deutschland – Zero – Version 2.0, updated daily. See docs/research/nrw-open-data.md.
type NRWSource struct {
	Name string
	URL  string
}

var DefaultNRWSources = []NRWSource{
	{"vergabe.NRW", "https://www.evergabe.nrw.de/VMPSatellite/opendata?id=0bb4c8bc-514f-49bf-a490-d93103c377f0"},
	{"Metropole Ruhr", "https://www.vergabe.metropoleruhr.de/VMPSatellite/opendata?id=4985b1a5-d2e8-4611-a4c6-20694a130bb3"},
	{"Rheinland", "https://www.vmp-rheinland.de/VMPSatellite/opendata?id=35eb26cf-9d6c-4780-903a-89059f382b03"},
	{"BLB NRW", "https://evergabe.blb.nrw.de/Vergabe/opendata?id=f33b7b4a-082d-4bbb-b176-d8b4ebf75a51"},
	{"Westfalen", "https://www.vergabe-westfalen.de/VMPSatellite/opendata?id=d5a5e23b-5059-4a2d-9c2f-409de53790f6"},
	{"Wirtschaftsregion Aachen", "https://www.vergaben-wirtschaftsregion-aachen.de/VMPSatellite/opendata?id=1ec5f6d2-e483-4de9-9d24-6517b091abb1"},
}

type VergabeNRW struct {
	Sources  []NRWSource
	Client   *http.Client
	Attempts int
	Backoff  time.Duration
	MaxBytes int64
	Now      func() time.Time
	// MinInterval skips a marketplace that was fetched successfully less than this long ago. The exports are
	// rebuilt once a day (23:00 by default), so the hourly scheduler need not download ~20 MB every hour.
	// Needs a VergabeNRW from NewVergabeNRW (shared state); zero disables it.
	MinInterval time.Duration
	last        *lastFetch
}

type lastFetch struct {
	mu sync.Mutex
	at map[string]time.Time
}

func NewVergabeNRW(minInterval time.Duration) VergabeNRW {
	return VergabeNRW{MinInterval: minInterval, last: &lastFetch{at: map[string]time.Time{}}}
}

func (v VergabeNRW) recent(source string) bool {
	if v.last == nil || v.MinInterval <= 0 {
		return false
	}
	v.last.mu.Lock()
	defer v.last.mu.Unlock()
	at, ok := v.last.at[source]
	return ok && v.now().Sub(at) < v.MinInterval
}

func (v VergabeNRW) markFetched(source string) {
	if v.last == nil {
		return
	}
	v.last.mu.Lock()
	defer v.last.mu.Unlock()
	v.last.at[source] = v.now()
}

const nrwSourceName = "vergabe.nrw"

func (v VergabeNRW) Name() string { return nrwSourceName }

type FetchStats struct {
	Source                        string
	Files, Kept, NotCall, Expired int
	Broken                        int
	Err                           error
}

func (v VergabeNRW) Fetch(ctx context.Context, _ time.Time) ([]RawNotice, error) {
	sources := v.Sources
	if len(sources) == 0 {
		sources = DefaultNRWSources
	}
	var out []RawNotice
	var errs []error
	seen := map[string]bool{}
	skipped := 0
	for _, s := range sources {
		if v.recent(s.URL) {
			skipped++
			continue
		}
		raws, st := v.FetchSource(ctx, s)
		if st.Err != nil {
			slog.Warn("ingest: marketplace failed", "source", s.Name, "error", st.Err)
			errs = append(errs, fmt.Errorf("%s: %w", s.Name, st.Err))
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		v.markFetched(s.URL)
		slog.Info("ingest: marketplace fetched", "source", s.Name, "files", st.Files, "kept", st.Kept,
			"not_call", st.NotCall, "expired", st.Expired, "broken", st.Broken)
		for _, r := range raws {
			if !seen[r.SourceID] {
				seen[r.SourceID] = true
				out = append(out, r)
			}
		}
	}
	if len(errs) > 0 && len(errs) == len(sources)-skipped {
		return nil, fmt.Errorf("all vergabe.NRW marketplaces failed: %w", errors.Join(errs...))
	}
	return out, nil
}

func (v VergabeNRW) FetchSource(ctx context.Context, s NRWSource) ([]RawNotice, FetchStats) {
	st := FetchStats{Source: s.Name}
	body, err := v.download(ctx, s.URL)
	if err != nil {
		st.Err = err
		return nil, st
	}
	host := ""
	if u, err := url.Parse(s.URL); err == nil {
		host = u.Hostname()
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		st.Err = fmt.Errorf("not a zip archive (%d bytes): %w", len(body), err)
		return nil, st
	}
	now := v.now()
	var out []RawNotice
	names := make([]*zip.File, 0, len(zr.File))
	for _, f := range zr.File {
		base := path.Base(f.Name)
		if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(base), ".xml") || strings.EqualFold(base, "index.xml") {
			continue
		}
		names = append(names, f)
	}
	sort.Slice(names, func(i, j int) bool { return names[i].Name < names[j].Name })
	for _, f := range names {
		st.Files++
		data, err := readZipFile(f, 20<<20)
		if err != nil {
			st.Broken++
			slog.Warn("ingest: unreadable notice file", "source", s.Name, "file", f.Name, "error", err)
			continue
		}
		id := strings.TrimSuffix(path.Base(f.Name), path.Ext(f.Name))
		n, err := parseNRWNotice(data, id, host)
		var nc errNotACall
		switch {
		case errors.As(err, &nc):
			st.NotCall++
			continue
		case err != nil:
			st.Broken++
			slog.Warn("ingest: unparsable notice", "source", s.Name, "file", f.Name, "error", err)
			continue
		}
		if n.DeadlineAt != nil && n.DeadlineAt.Before(now) {
			st.Expired++
			continue
		}
		payload, err := json.Marshal(n)
		if err != nil {
			st.Broken++
			continue
		}
		st.Kept++
		out = append(out, RawNotice{Source: nrwSourceName, SourceID: n.ID, Payload: payload})
	}
	if st.Files == 0 {
		st.Err = fmt.Errorf("export contains no notice files")
	}
	return out, st
}

func (v VergabeNRW) Normalize(raw RawNotice, now time.Time) (Notice, error) {
	var n nrwNotice
	if err := json.Unmarshal(raw.Payload, &n); err != nil {
		return Notice{}, err
	}
	if n.ID == "" || n.Title == "" || n.Buyer == "" {
		return Notice{}, fmt.Errorf("notice missing id, title or buyer")
	}
	published := now
	if n.PublishedAt != nil {
		published = *n.PublishedAt
	}
	// NOTICE_NAT carries no publication date: the first ingest time stands in, and upsert never overwrites it.
	out := Notice{Source: nrwSourceName, SourceID: n.ID, Version: max(n.Version, 1), Title: n.Title,
		Description: n.Description, Buyer: n.Buyer, Place: n.Place, NUTS: n.NUTS, CPV: n.CPV, Procedure: n.Procedure,
		ValueCents: n.ValueCents, DeadlineAt: n.DeadlineAt, PublishedAt: published, PortalURL: n.PortalURL, Raw: raw.Payload}
	if out.CPV == nil {
		out.CPV = []string{}
	}
	if out.Procedure == "" {
		out.Procedure = "procedure.other"
	}
	return out, nil
}

func (v VergabeNRW) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

func (v VergabeNRW) download(ctx context.Context, u string) ([]byte, error) {
	attempts, backoff, maxBytes := v.Attempts, v.Backoff, v.MaxBytes
	if attempts <= 0 {
		attempts = 3
	}
	if backoff <= 0 {
		backoff = 5 * time.Second
	}
	if maxBytes <= 0 {
		maxBytes = 200 << 20
	}
	client := v.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	var last error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff << (i - 1)):
			}
		}
		body, retry, err := downloadOnce(ctx, client, u, maxBytes)
		if err == nil {
			return body, nil
		}
		last = err
		if !retry || ctx.Err() != nil {
			break
		}
	}
	return nil, last
}

func downloadOnce(ctx context.Context, client *http.Client, u string, maxBytes int64) ([]byte, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", "tender-assistant/0.1 (+https://github.com/welt-67/tender-assistant)")
	req.Header.Set("Accept", "application/zip, */*")
	resp, err := client.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		retry := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return nil, retry, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, true, err
	}
	if int64(len(body)) > maxBytes {
		return nil, false, fmt.Errorf("export larger than %d bytes", maxBytes)
	}
	if len(body) < 4 || !bytes.HasPrefix(body, []byte("PK")) {
		// Maintenance pages come back as HTML with status 200; retry those.
		return nil, true, fmt.Errorf("response is not a zip archive (%d bytes)", len(body))
	}
	return body, false, nil
}

func readZipFile(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("file larger than %d bytes", limit)
	}
	return b, nil
}
