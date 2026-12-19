# 0006: Tenant and data model rules
Status: proposed

Decision: Keycloak organisation = tenant; row-level security on all tenant tables; public notices and facts global; vault per tenant with per-tenant encryption and audit log; every fact has provenance (doc, page, quote, model, prompt version).
Consequences: extraction quality is auditable; deletion requests are tenant-scoped.
