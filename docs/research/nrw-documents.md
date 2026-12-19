# NRW tender documents: anonymous access

Checked 2026-12-18 against live notices from the vergabe.NRW open-data export.

- **[observed]** `https://<marketplace>/VMPSatellite/notice/<notice id>/documents` lists all Vergabeunterlagen without
  login and offers `documents/archive/Vergabeunterlagen_<id>.zip` (needs the session cookie from the list page).
  Tested on evergabe.nrw.de (EU VgV and national UVgO) and vergabe.metropoleruhr.de (VOB). Other 4 marketplaces
  **[unverified]**.
- **[observed]** Portal folders: `address`, `serviceDescription`, `filledByCompany`, `contractCondition`, `misc`; in
  the ZIP `anschreiben`, `leistungsbeschreibungen`, `vom_unternehmen_auszufuellende_dokumente`, `vertragsbedingungen`,
  `sonstiges`. GAEB `.D83` files appear under `serviceDescription`.
- **[stated]** VMP NRW Nutzungsbedingungen §5 (X) forbid passing "angeforderte Vergabeunterlagen an Dritte"; nothing
  on automated access. https://www.vergabe.nrw.de/wirtschaft/nutzungsbedingungen-vmp-nrw
- **[inference]** Fetching per tenant on the firm's own action, never sharing across tenants, keeps us closest to
  acting for the firm. Needs legal review before pilots; ADR 0008 must be updated (backlog 1.8).
