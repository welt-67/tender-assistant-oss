# 0003: Python parser sidecar (Docling)
Status: proposed

Context: German tender PDFs/DOCX need layout and table parsing; Go has no equivalent. Factory rule allows Python for scripts and prototypes only.
Decision: a small Python sidecar behind an HTTP API for document parsing only; GAEB and XLSX stay in Go. Owner approved Python for this (2026-12-17).
Consequences: second runtime to build and monitor; revisit if a Go or managed option matches quality. Evaluate Docling against a golden set before committing.
