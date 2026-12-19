package alerts_test

import (
	"context"
	"net"
	"net/textproto"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/alerts"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/seed"
)

type mail struct {
	from, to string
	data     string
}

type smtpServer struct {
	addr   string
	reject bool
	mu     sync.Mutex
	mails  []mail
}

func startSMTP(t *testing.T, reject bool) *smtpServer {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	s := &smtpServer{addr: l.Addr().String(), reject: reject}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *smtpServer) serve(c net.Conn) {
	defer c.Close()
	tp := textproto.NewConn(c)
	_ = tp.PrintfLine("220 test")
	var m mail
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			_ = tp.PrintfLine("250 test")
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			m.from = strings.Trim(line[len("MAIL FROM:"):], "<> ")
			_ = tp.PrintfLine("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			if s.reject {
				_ = tp.PrintfLine("550 mailbox unavailable")
				continue
			}
			m.to = strings.Trim(line[len("RCPT TO:"):], "<> ")
			_ = tp.PrintfLine("250 ok")
		case cmd == "DATA":
			_ = tp.PrintfLine("354 go")
			var raw strings.Builder
			for {
				l, err := tp.R.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				raw.WriteString(l)
			}
			m.data = raw.String()
			s.mu.Lock()
			s.mails = append(s.mails, m)
			s.mu.Unlock()
			_ = tp.PrintfLine("250 queued")
		case cmd == "QUIT":
			_ = tp.PrintfLine("221 bye")
			return
		default:
			_ = tp.PrintfLine("250 ok")
		}
	}
}

func (s *smtpServer) received() []mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]mail(nil), s.mails...)
}

func openStore(t *testing.T) *db.Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	store, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	if _, err := store.Pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return store
}

func exec(t *testing.T, store *db.Store, sql string, args ...any) {
	t.Helper()
	if err := store.System(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func scan(t *testing.T, store *db.Store, sql string, dest ...any) {
	t.Helper()
	if err := store.System(context.Background(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql).Scan(dest...)
	}); err != nil {
		t.Fatal(err)
	}
}

func addNotice(t *testing.T, store *db.Store, sourceID, title string, cpv []string, nuts string, deadline *time.Time) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := store.System(context.Background(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `INSERT INTO notices (source, source_id, title, buyer, cpv, nuts, deadline_at, published_at, raw)
			VALUES ('test', $1, $2, 'Stadt Rheinfeld (fiktiv)', $3, $4, $5, now(), '{}') RETURNING id`,
			sourceID, title, append([]string{}, cpv...), nuts, deadline).Scan(&id)
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestMatchAndDigest(t *testing.T) {
	store := openStore(t)
	ctx := context.Background()
	tenant, err := seed.Demo(ctx, store, "einkauf@muster.example")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Date(2099, 1, 22, 9, 0, 0, 0, time.UTC)
	past := time.Now().Add(-time.Hour)
	bma := addNotice(t, store, "BMA", "Brandmeldeanlage Gesamtschule", []string{"45312100"}, "DEA23", &deadline)
	rwa := addNotice(t, store, "RWA", "Wartung Rauchabzug", nil, "DEA11", nil)
	cleaning := addNotice(t, store, "REIN", "Unterhaltsreinigung", []string{"90911200"}, "DEA23", &deadline)
	bavaria := addNotice(t, store, "BY", "Brandmeldeanlage München", []string{"45312100"}, "DE212", &deadline)
	expired := addNotice(t, store, "ALT", "Brandmeldeanlage alt", []string{"45312100"}, "DEA23", &past)

	n, err := alerts.MatchNotices(ctx, store, []uuid.UUID{bma, rwa, cleaning, bavaria, expired})
	if err != nil || n != 2 {
		t.Fatalf("match: %d alerts, %v; want 2 (BMA, RWA)", n, err)
	}
	var fit string
	var created int
	scan(t, store, `SELECT a.fit, (SELECT count(*) FROM signals WHERE kind = 'alert.created' AND tenant_id = a.tenant_id)
		FROM alerts a JOIN notices n ON n.id = a.notice_id WHERE n.source_id = 'BMA'`, &fit, &created)
	if fit != "high" || created != 2 {
		t.Fatalf("BMA fit %s, %d alert.created signals", fit, created)
	}
	if n, err = alerts.MatchNotices(ctx, store, []uuid.UUID{bma}); err != nil || n != 1 {
		t.Fatalf("rematch: %d %v", n, err)
	}
	scan(t, store, `SELECT count(*) FROM signals WHERE kind = 'alert.created'`, &created)
	if created != 2 {
		t.Fatalf("a rematch must update the alert without a second signal: %d", created)
	}
	if n, err := alerts.MatchNotices(ctx, store, nil); err != nil || n != 0 {
		t.Fatalf("no notices: %d %v", n, err)
	}

	failing := startSMTP(t, true)
	sent, err := alerts.Digest(ctx, store, alerts.Mailer{Addr: failing.addr, From: "alerts@tender.example"}, "https://app.example")
	if err != nil || sent != 0 {
		t.Fatalf("failed send: %d %v", sent, err)
	}
	var unsent int
	var failedSignals int
	scan(t, store, `SELECT (SELECT count(*) FROM alerts WHERE sent_at IS NULL),
		(SELECT count(*) FROM signals WHERE kind = 'digest.sent' AND state = 'failed')`, &unsent, &failedSignals)
	if unsent != 2 || failedSignals != 1 {
		t.Fatalf("after failed send: %d alerts unsent, %d failed signals", unsent, failedSignals)
	}

	mailbox := startSMTP(t, false)
	mailer := alerts.Mailer{Addr: mailbox.addr, From: "alerts@tender.example"}
	if sent, err = alerts.Digest(ctx, store, mailer, "https://app.example"); err != nil || sent != 1 {
		t.Fatalf("digest: %d %v", sent, err)
	}
	mails := mailbox.received()
	if len(mails) != 1 {
		t.Fatalf("%d mails", len(mails))
	}
	m := mails[0]
	if m.from != "alerts@tender.example" || m.to != "einkauf@muster.example" {
		t.Fatalf("envelope %s -> %s", m.from, m.to)
	}
	for _, want := range []string{
		"Subject: 2 neue passende Ausschreibungen\r\n",
		"Content-Type: text/plain; charset=UTF-8",
		"- Brandmeldeanlage Gesamtschule (Stadt Rheinfeld (fiktiv)), Angebotsfrist: 22.01.2099 10:00, Passung: ",
		"- Wartung Rauchabzug (Stadt Rheinfeld (fiktiv)), Angebotsfrist: unbekannt, Passung: ",
		"  Ansehen: https://app.example/\r\n",
		"Keine Rechtsberatung.",
	} {
		if !strings.Contains(m.data, want) {
			t.Errorf("mail lacks %q:\n%s", want, m.data)
		}
	}
	if strings.Index(m.data, "Brandmeldeanlage Gesamtschule") > strings.Index(m.data, "Wartung Rauchabzug") {
		t.Error("higher score must come first")
	}
	if strings.Contains(strings.ReplaceAll(m.data, "\r\n", ""), "\n") {
		t.Error("body lines must end in CRLF")
	}
	var lastDigest *time.Time
	var doneSignals int
	scan(t, store, `SELECT (SELECT count(*) FROM alerts WHERE sent_at IS NULL), last_digest_at,
		(SELECT count(*) FROM signals WHERE kind = 'digest.sent' AND state = 'done' AND tenant_id = p.tenant_id)
		FROM profiles p WHERE p.tenant_id = '`+tenant.String()+`'`, &unsent, &lastDigest, &doneSignals)
	if unsent != 0 || lastDigest == nil || doneSignals != 1 {
		t.Fatalf("after digest: %d unsent, last digest %v, %d done signals", unsent, lastDigest, doneSignals)
	}

	if sent, err = alerts.Digest(ctx, store, mailer, "https://app.example"); err != nil || sent != 0 || len(mailbox.received()) != 1 {
		t.Fatalf("second digest must send nothing: %d %v", sent, err)
	}

	later := addNotice(t, store, "SPR", "Sprinkleranlage Halle", []string{"45343000"}, "DEA23", &deadline)
	ignored := addNotice(t, store, "RWM", "Rauchwarnmelder Wohnungen", nil, "DEA23", &deadline)
	if _, err := alerts.MatchNotices(ctx, store, []uuid.UUID{later, ignored}); err != nil {
		t.Fatal(err)
	}
	exec(t, store, `UPDATE alerts SET feedback = 'irrelevant' WHERE notice_id = $1`, ignored)
	if sent, err = alerts.Digest(ctx, store, mailer, "https://app.example"); err != nil || sent != 1 {
		t.Fatalf("third digest: %d %v", sent, err)
	}
	third := mailbox.received()[1].data
	if !strings.Contains(third, "Subject: 1 neue passende Ausschreibungen") || strings.Contains(third, "Rauchwarnmelder") {
		t.Fatalf("alerts marked irrelevant must not be mailed:\n%s", third)
	}

	exec(t, store, `UPDATE profiles SET digest_email = ''`)
	exec(t, store, `UPDATE alerts SET sent_at = NULL`)
	if sent, err = alerts.Digest(ctx, store, mailer, "https://app.example"); err != nil || sent != 0 {
		t.Fatalf("a profile without digest address gets no mail: %d %v", sent, err)
	}
}

func TestRematchSkipsExpiredNotices(t *testing.T) {
	store := openStore(t)
	ctx := context.Background()
	if _, err := seed.Demo(ctx, store, ""); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().Add(48 * time.Hour)
	past := time.Now().Add(-time.Hour)
	addNotice(t, store, "OPEN", "Brandmeldeanlage", []string{"45312100"}, "DEA23", &soon)
	addNotice(t, store, "OPEN-NO-DEADLINE", "Rauchabzug", nil, "DEA23", nil)
	addNotice(t, store, "CLOSED", "Brandmeldeanlage", []string{"45312100"}, "DEA23", &past)
	n, err := alerts.Rematch(ctx, store)
	if err != nil || n != 2 {
		t.Fatalf("rematch: %d %v, want the 2 open notices", n, err)
	}
}
