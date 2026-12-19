# 0008: Ingestion order and document access
Status: proposed

Decision: sources in order TED API, Datenservice Oeffentlicher Einkauf, vergabe.nrw.de open data; portal scraping only if terms allow. PoC: users upload tender documents themselves; no login automation. Later option: user-side agent with the user's own portal login.
Consequences: avoids ToS and database-right risk; adds upload friction. Licences and terms are verified in day 0-1 before any adapter ships.
