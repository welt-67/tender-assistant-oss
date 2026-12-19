# 0015: Connected document sources (SMB, S3, SharePoint) as connector plugins
Status: proposed (2026-12-18), needs owner review. Merged with PR 25; NFS and the local setup added 2026-12-19.

Context: the owner asked for connectors to SMB, S3 and SharePoint. Firms keep their certificates, insurance
confirmations, reference letters and old offers on a file share, in a bucket or in SharePoint, not on their laptop.
Uploading them one by one into the document library (ADR 0011) is the step that makes a pilot stall, and a library
that is not kept in sync goes stale when a certificate is renewed.

Decision:
1. **Connector plugins.** `internal/connectors` holds a small registry. A plugin is one Go file that registers a
   `Plugin{Kind, Fields, New}`; `New` returns a `Connector` with `Check`, `Walk`, `Open` and `Close`. Fields say
   which settings are required and which are secret, so the API (`GET /document-sources/plugins`) and the web form
   need no code per plugin. Plugins are compiled in, not loaded at runtime (Go plugins are fragile; a new source is a
   short PR). Four plugins ship:
   - `smb`: SMB 2/3 with NTLM user and password, via `github.com/cloudsoda/go-smb2` (maintained fork used by rclone).
   - `nfs`: NFSv4 over TCP (port 2049, no portmapper), AUTH_SYS with configurable uid/gid, via
     `github.com/kha7iq/go-nfs-client` (pure Go; small and dated, so the plugin is the only place that touches it).
   - `s3`: AWS S3 or any S3-compatible store (Hetzner, IONOS, MinIO), via `github.com/minio/minio-go/v7`.
   - `sharepoint`: a SharePoint document library through Microsoft Graph with an Entra ID app (client credentials).
     We recommend the `Sites.Selected` application permission granted for the one site, read only. Plain HTTP and
     `golang.org/x/oauth2`, no Microsoft SDK.
2. **Read only, pull only.** We list and download; we never write, move or delete in the firm's storage. The worker
   syncs each source every `interval_minutes` (default 60, minimum 5) and on "Jetzt abgleichen".
3. **Sync rules.** Only types the parser reads (PDF, DOCX, TXT, MD) up to 50 MB. A file is imported again only when its
   version changes (S3 ETag, SharePoint cTag, SMB mtime + size). Imported files go through the normal library path:
   same SHA-256 stored once, one extraction job, token budget checked per file (sync stops with status `budget`).
   At most 200 files per run; the rest follow in the next run right away, so a first sync of a big share does not
   burn the pilot budget in one go unnoticed. Files deleted in the source are marked gone but their documents stay
   (the library keeps documents until the user deletes them). A document the user deleted is not imported again
   until the file changes. Disconnecting a source keeps its documents.
4. **Credentials.** Secret fields are encrypted with AES-256-GCM, bound to tenant and source id, key from
   `SOURCE_SECRET_KEY` (local compose generates one into the files volume). NFS has no secret: access is decided by
   the NAS export rules. The API never returns them, only which
   secret fields are set. Settings, paths and errors are tenant data under RLS like every other table.
5. **Network guard.** In hosted mode SMB and NFS hosts and S3 endpoints must resolve to public addresses (no loopback,
   private, link-local or CGNAT ranges, checked at dial time) and S3 must use HTTPS; SharePoint only talks to
   `*.sharepoint.com` and Microsoft Graph. `SOURCE_ALLOW_PRIVATE_HOSTS=true` lifts this for self-hosted or local use.
6. **Observability.** Spans `source.check/sync/walk/download`, metrics `sources.syncs`, `sources.sync.duration`,
   `sources.files`, signals `source.sync` and `doc.uploaded` (scope `source`) per imported file.

7. **Local setup** (`make up-sources`, compose profile `sources`): one host folder `dev/sources/` (gitignored, seeded
   with the library fixtures) served three ways: S3 by the Versity S3 Gateway (`versity/versitygw`, Apache-2.0,
   posix backend, bucket `firma` = the folder), SMB by Samba and NFSv4 by NFS-Ganesha (userspace, no kernel module),
   both built from Ubuntu packages in `deploy/sources/`. Ganesha cannot serve a macOS bind mount reliably, so it
   copies the folder into a volume every 20 s. MinIO is not used. `make test-sources` runs the connector tests
   against the three containers.

Consequences: a firm connects its storage once and the library follows it. Open points:
- **SMB and NFS from a hosted app** only work if the share is reachable from the internet or through a VPN. Most office
  NAS shares are not. For pilots either run the stack in the firm's network, use S3/SharePoint, or add a small sync
  agent on site later (not in this PoC).
- SharePoint needs an admin of the firm's Microsoft 365 tenant to register the app and grant the site. Delegated
  sign-in ("mit Microsoft anmelden") would be easier for firms but needs our own multi-tenant app; later.
- Verified here: S3 against an in-process fake and the Versity container, SharePoint against a fake Graph server,
  SMB and NFS against the Samba and Ganesha containers; the app synced all three containers end to end. Not
  verified: a real Microsoft 365 tenant, AWS itself, Windows Server SMB, a NAS's NFS server, and the containers on
  macOS (built and run on Linux only).
- Kerberos for SMB, SharePoint delta queries instead of full listing, and other sources (Google Drive, Dropbox,
  Nextcloud/WebDAV) are each one more plugin when a pilot needs them.
