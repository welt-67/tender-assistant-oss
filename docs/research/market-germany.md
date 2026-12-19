---
name: German tender market
description: Market size, legal framework, data sources, price points, RDG cautions
---
# German Vergabe market (research 2026-12-17)

Items marked [unverified] were not confirmed by a fetched source.

## Size
- 2024 (Destatis Vergabestatistik): 199,334 awards, EUR 135.2 bn. By value: Bau 47.7, Dienstleistungen 44.5, Lieferungen 43.0 bn.
  https://www.bundeswirtschaftsministerium.de/Redaktion/DE/Publikationen/Wirtschaft/vergabestatistik-gesamtjahr-2024.html
- Below EU thresholds ~175,700 awards (~88% by count, own arithmetic [unverified comparability]); öffentliche Ausschreibung 68,297, beschränkte 33,139, Direktvergabe 48,662. https://blog.cosinex.de/2026/05/22/vergabestatistik-2021-2024-auswertung/
- No reliable SME share found [unverified].

## Law
- EU thresholds 2026-2027 (net): Liefer/Dienst EUR 216,000 (oberste Bundesbehörden 140,000), Bau EUR 5,404,000. https://www.ihk.de/hannover/hauptnavigation/unternehmensfoerderung/oeffentliches-auftragswesen/aktuell-auftragswesen/neue-schwellenwerte-fuer-eu-ausschreibungen-fuer-2026-und-2027-6927176
- Vergabebeschleunigungsgesetz in force 1 July 2026: direct award limit EUR 50,000 (scope federal vs Länder unclear), wider Eigenerklärungen. https://www.ihk.de/freiburg/unternehmen-beraten/recht-steuern/weitere-themen/vergabebeschleunigungsgesetz-2026-in-kraft-7138102
- Above: GWB/VgV/VOB-A EU; below: UVgO (state by state), VOB/A, Landesvergabegesetze [unverified]. EEE/ESPD, PQ-VOL/AVPQ [unverified]. Nachforderung § 56 VgV.

## Data sources
- TED API v3 (api.ted.europa.eu): anonymous search, eForms XML, 700 req/min, above-threshold only; licence unread. https://docs.ted.europa.eu/api/latest/index.html
- Datenservice Öffentlicher Einkauf (oeffentlichevergabe.de): federal/Länder/municipal notices in eForms-DE, open data interface; licence and below-threshold coverage unverified. https://vergabeblog.de/2023-10-31/bescha-erfolgreicher-start-des-datenservice-oeffentlicher-einkauf/
- Portal APIs/terms not verified. NRW open data: https://www.vergabe.nrw.de/system/files/media/document/file/OpenDatavNRW.pdf

## Price points
- Alert-only services cost roughly EUR 20-90/month; AI bid-preparation tools are priced for mid-sized bid teams
  or on request [unverified, from public pricing pages].
- Gap (inference): EUR 100-300/month AI bid prep for micro firms.

## Cautions
- RDG: formal bid review/exclusion questions can be legal services; contested. Keep generic, checklist-style, get an opinion. https://vergabeblog.de/2025-07-31/outsourcing-der-vergabestelle-das-rdg-errichtet-schranken/ (authority side, bidder side unverified)
- GDPR not researched. Database right (§ 87a UrhG) and portal ToS before crawling.
