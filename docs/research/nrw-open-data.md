---
name: vergabe.NRW open data
description: The first real notice source: what it is, its licence, format, coverage and limits
---
# vergabe.NRW open data (checked 2026-12-17)

## Source and licence
- **[stated]** The open.nrw dataset "Ausschreibungen des Vergabemarktplatzes NRW"
  (<https://open.nrw/dataset/ausschreibungen_des_vergabemarktplatzes_nrw_1587477165>) lists six exports, one per
  marketplace: evergabe.nrw.de, vergabe.metropoleruhr.de, vmp-rheinland.de, evergabe.blb.nrw.de, vergabe-westfalen.de,
  vergaben-wirtschaftsregion-aachen.de. Publisher: Ministerium der Finanzen des Landes NRW. Update: daily.
- **[stated]** Licence for every resource: Datenlizenz Deutschland – Zero – Version 2.0
  (<https://www.govdata.de/dl-de/zero-2-0>). It allows use, copying and changes without conditions and without
  attribution. We still keep the marketplace host and notice id on every notice (provenance, ADR 0006).
- **[inference]** Because the data is published as open data under a zero licence, ADR 0008's concern about portal
  terms and database rights does not apply to these exports. Scraping the portal HTML is not needed and not done.
  The tender documents themselves stay behind the portal; users still upload them (ADR 0008).

## Format
- **[stated, observed]** `GET .../opendata?id=<uuid>` returns `application/zip`, file name `YYYYMMDD.zip`, about
  1-4 MB, no ETag or Last-Modified. Content: `index.xml` (id, scope NAT/EU, contracting rule, procedure label) and
  one XML file per notice named `<notice id>.xml`.
- **[stated]** The generic cosinex documentation (the marketplace vendor) says the archive is rebuilt once a day at
  23:00 by default and holds every currently published notice; it may be cleaned of non-public fields, so files are
  well-formed but not always schema-valid.
- **[observed 2026-12-16 export]** 4,622 files over the six marketplaces: 2,144 `NOTICE_NAT` (national, below EU
  thresholds) and 2,478 eForms (UBL 2.3, profile `eforms-de`). Most are award or ex-post notices.

## What the adapter keeps (`internal/ingest/nrw*.go`)
- eForms: notices whose `NoticeTypeCode` is in the `competition` list, and `pin-cfc*`. NOTICE_NAT: everything except
  ex-post/ex-ante transparency, award, modification and prior-information labels, and entries without a buyer
  (standing qualification systems).
- Calls whose deadline has passed are dropped. For two-stage procedures the participation deadline counts.
- Observed on 2026-12-17: 997 open calls (vergabe.NRW 220, Metropole Ruhr 214, Westfalen 229, Rheinland 143,
  BLB 114, Aachen 77); 3 without a deadline; 5 files without a buyer skipped; 48 alerts for the demo Brandschutz profile.

## Known limits
- **[observed]** NOTICE_NAT has no publication date and no NUTS code. The first import time stands in for the
  publication date; NUTS is set to `DEA` (NRW) for German places. Alert profiles with finer NUTS prefixes
  (e.g. `DEA2`) only match eForms notices until we add a postcode-to-NUTS lookup.
- **[observed]** Estimated values are rare (44 of 997) and sometimes placeholders (1.00 EUR, ignored).
- **[inference]** National corrections change the file without a version; the upsert treats a changed payload as a
  new version. Notices that leave the export (deadline passed, withdrawn) stay in our database unchanged.
- **[unverified]** Whether every NRW municipality publishes through one of these six marketplaces. Some use other
  platforms (e.g. DTVP, subreport); those need TED or the Datenservice Öffentlicher Einkauf.
