//go:build live

package ingest

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestNRWLive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	v := VergabeNRW{Backoff: 2 * time.Second}
	now := time.Now()
	total := 0
	var sample []Notice
	for _, s := range DefaultNRWSources {
		raws, st := v.FetchSource(ctx, s)
		if st.Err != nil {
			t.Errorf("%s: %v", s.Name, st.Err)
			continue
		}
		t.Logf("%-26s files=%4d kept=%4d not_call=%4d expired=%4d broken=%d", s.Name, st.Files, st.Kept, st.NotCall, st.Expired, st.Broken)
		if st.Kept == 0 {
			t.Errorf("%s: no open calls kept", s.Name)
		}
		if st.Broken*100 > st.Files {
			t.Errorf("%s: %d of %d files unparsable (more than 1%%)", s.Name, st.Broken, st.Files)
		}
		var noDeadline, noCPV, noNUTS, noURL int
		for _, r := range raws {
			n, err := v.Normalize(r, now)
			if err != nil {
				t.Errorf("%s %s: normalize: %v", s.Name, r.SourceID, err)
				continue
			}
			if n.DeadlineAt == nil {
				noDeadline++
			}
			if len(n.CPV) == 0 {
				noCPV++
			}
			if n.NUTS == "" {
				noNUTS++
			}
			if n.PortalURL == "" {
				noURL++
			}
			if len(sample) < 400 {
				sample = append(sample, n)
			}
		}
		t.Logf("%-26s missing: deadline=%d cpv=%d nuts=%d url=%d", s.Name, noDeadline, noCPV, noNUTS, noURL)
		if noDeadline*20 > len(raws) {
			t.Errorf("%s: %d of %d open calls without deadline (more than 5%%)", s.Name, noDeadline, len(raws))
		}
		if noURL > 0 {
			t.Errorf("%s: %d notices without portal URL", s.Name, noURL)
		}
		total += len(raws)
	}
	if out := os.Getenv("NRW_LIVE_DUMP"); out != "" {
		for i := range sample {
			sample[i].Raw = nil
		}
		b, _ := json.MarshalIndent(sample, "", "  ")
		_ = os.WriteFile(out, b, 0o644)
	}
	t.Logf("total open calls: %d", total)
}
