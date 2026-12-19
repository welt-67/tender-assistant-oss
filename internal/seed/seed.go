package seed

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/vault"
)

const DemoExternalID = "demo"

func ptr[T any](v T) *T { return &v }

func date(t time.Time) *openapi_types.Date { return &openapi_types.Date{Time: t} }

func Demo(ctx context.Context, store *db.Store, digestEmail string) (uuid.UUID, error) {
	var tid uuid.UUID
	err := store.System(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO tenants (name, external_id) VALUES ('Muster Brandschutz GmbH (Demo)', $1)
			ON CONFLICT (external_id) DO UPDATE SET name = excluded.name RETURNING id`, DemoExternalID).Scan(&tid)
	})
	if err != nil {
		return tid, err
	}
	now := time.Now()
	return tid, store.Tenant(ctx, tid, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT exists(SELECT 1 FROM vault_company)`).Scan(&exists); err != nil || exists {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO profiles (tenant_id, cpv_prefixes, nuts_prefixes, keywords, value_min, value_max, digest_email)
			VALUES ($1, '{45312,45343,31625,50413}', '{DEA}', '{Brandschutz,Brandmelde,Rauchabzug,Feuerlösch,Rauchwarnmelder,Sprinkler}',
			1000000, 200000000, $2) ON CONFLICT (tenant_id) DO NOTHING`, tid, digestEmail); err != nil {
			return err
		}
		year := now.Year()
		turnover := []api.TurnoverYear{{Year: year - 3, AmountCents: 98000000}, {Year: year - 2, AmountCents: 112000000}, {Year: year - 1, AmountCents: 124000000}}
		if err := vault.PutCompany(ctx, tx, tid, api.Company{
			Name: "Muster Brandschutz GmbH", LegalForm: ptr("GmbH"), Street: ptr("Beispielweg 12"), Zip: ptr("50667"),
			City: ptr("Köln"), RegisterCourt: ptr("Amtsgericht Köln"), RegisterNumber: ptr("HRB 000000 (Demo)"),
			VatId: nil, Employees: ptr(14), Turnover: &turnover, ContactName: ptr("Erika Muster"),
			ContactEmail: ptr("buero@muster-brandschutz.example"), ContactPhone: ptr("0221 000000"),
		}); err != nil {
			return err
		}
		certs := []api.CertificateInput{
			{Type: "DIN 14675", Issuer: "Zertifizierungsstelle Beispiel e.V.", ValidFrom: date(now.AddDate(-1, 0, 0)), ValidTo: date(now.AddDate(2, 0, 0))},
			{Type: "Betriebshaftpflicht", Issuer: "Beispiel Versicherung AG", ValidFrom: date(now.AddDate(0, -11, 0)), ValidTo: date(now.AddDate(0, 0, 20)),
				Note: ptr("Deckungssumme 5.000.000 EUR")},
			{Type: "Handwerksrolle", Issuer: "Handwerkskammer (Demo)", ValidFrom: date(now.AddDate(-8, 0, 0))},
		}
		for _, c := range certs {
			if _, err := vault.CreateCertificate(ctx, tx, tid, c); err != nil {
				return err
			}
		}
		refs := []api.ReferenceInput{
			{ProjectName: "Brandmeldeanlage Grundschule Am Park", Client: "Gemeinde Beispielfeld", Trade: "Brandschutz",
				ValueCents: ptr(int64(18500000)), StartedOn: date(now.AddDate(-1, -6, 0)), FinishedOn: date(now.AddDate(-1, 0, 0)),
				Description: ptr("Neubau BMA nach DIN 14675, 240 Melder"), ApprovedForSharing: ptr(true)},
			{ProjectName: "Rauchabzugsanlage Sporthalle Nord", Client: "Stadt Musterhausen", Trade: "Brandschutz",
				ValueCents: ptr(int64(7200000)), StartedOn: date(now.AddDate(-2, -3, 0)), FinishedOn: date(now.AddDate(-2, 0, 0)),
				Description: ptr("RWA-Erneuerung inkl. Steuerung"), ApprovedForSharing: ptr(true)},
			{ProjectName: "Feuerlöscher-Wartung Verwaltung", Client: "Kreis Beispielland", Trade: "Brandschutz",
				ValueCents: ptr(int64(1200000)), StartedOn: date(now.AddDate(-5, 0, 0)), FinishedOn: date(now.AddDate(-4, -6, 0)),
				ApprovedForSharing: ptr(false)},
		}
		for _, r := range refs {
			if _, err := vault.CreateReference(ctx, tx, tid, r); err != nil {
				return err
			}
		}
		return nil
	})
}
