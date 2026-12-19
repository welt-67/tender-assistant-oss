"""Parser sidecar (ADR 0003): turns PDF and DOCX into page texts for the Go pipeline.

PoC: pypdf for PDF text layers and python-docx for DOCX (one page per ~3000 chars, since DOCX has no fixed pages).
Docling (layout, tables, OCR for scans) is the planned engine; enable it with PARSER_ENGINE=docling once it is
evaluated on the golden set. It is not installed by default because it pulls in PyTorch (~2 GB).
"""

from __future__ import annotations

import io
import logging
import os
import time

from fastapi import FastAPI, File, HTTPException, UploadFile
from pydantic import BaseModel

from app import telemetry

log = logging.getLogger("parser")
ENGINE = os.environ.get("PARSER_ENGINE", "basic")
MAX_BYTES = 200 * 1024 * 1024
DOCX_PAGE_CHARS = 3000

app = FastAPI(title="tender-assistant parser sidecar", version="0.1.0")
telemetry.setup(app)


class Page(BaseModel):
    page: int
    text: str


class ParseResult(BaseModel):
    engine: str
    pages: list[Page]


def parse_pdf(data: bytes) -> list[Page]:
    from pypdf import PdfReader

    reader = PdfReader(io.BytesIO(data))
    return [Page(page=i + 1, text=(p.extract_text() or "")) for i, p in enumerate(reader.pages)]


def parse_docx(data: bytes) -> list[Page]:
    import docx

    d = docx.Document(io.BytesIO(data))
    lines: list[str] = [p.text for p in d.paragraphs]
    for table in d.tables:
        for row in table.rows:
            lines.append(" | ".join(c.text for c in row.cells))
    pages: list[Page] = []
    buf: list[str] = []
    size = 0
    for line in lines:
        buf.append(line)
        size += len(line) + 1
        if size >= DOCX_PAGE_CHARS:
            pages.append(Page(page=len(pages) + 1, text="\n".join(buf)))
            buf, size = [], 0
    if buf or not pages:
        pages.append(Page(page=len(pages) + 1, text="\n".join(buf)))
    return pages


def parse_docling(data: bytes, filename: str) -> list[Page]:  # pragma: no cover - optional engine
    import tempfile

    from docling.document_converter import DocumentConverter

    with tempfile.NamedTemporaryFile(suffix=os.path.splitext(filename)[1]) as f:
        f.write(data)
        f.flush()
        doc = DocumentConverter().convert(f.name).document
    pages = []
    for no in sorted(doc.pages):
        pages.append(Page(page=no, text=doc.export_to_markdown(page_no=no)))
    return pages


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "Healthy", "engine": ENGINE}


@app.post("/parse", response_model=ParseResult)
async def parse(file: UploadFile = File(...)) -> ParseResult:
    data = await file.read(MAX_BYTES + 1)
    if len(data) > MAX_BYTES:
        raise HTTPException(status_code=413, detail="file too large")
    name = (file.filename or "").lower()
    fmt = os.path.splitext(name)[1].lstrip(".") or "none"
    attrs = {"engine": ENGINE, "format": fmt}
    telemetry.parse_bytes.record(len(data), attrs)
    started = time.perf_counter()
    with telemetry.tracer.start_as_current_span("parser.parse", attributes={**attrs, "parser.bytes": len(data)}) as span:
        try:
            pages = _parse(name, data)
        except HTTPException as exc:
            telemetry.parse_duration.record(time.perf_counter() - started, {**attrs, "outcome": str(exc.status_code)})
            raise
        empty = sum(1 for p in pages if not p.text.strip())
        span.set_attribute("parser.pages", len(pages))
        span.set_attribute("parser.empty_pages", empty)
    telemetry.parse_duration.record(time.perf_counter() - started, {**attrs, "outcome": "ok"})
    telemetry.parse_pages.add(len(pages), attrs)
    telemetry.empty_pages.add(empty, attrs)
    return ParseResult(engine=ENGINE, pages=pages)


def _parse(name: str, data: bytes) -> list[Page]:
    try:
        if ENGINE == "docling":
            pages = parse_docling(data, name)
        elif name.endswith(".pdf"):
            pages = parse_pdf(data)
        elif name.endswith(".docx"):
            pages = parse_docx(data)
        else:
            raise HTTPException(status_code=415, detail="unsupported file type")
    except HTTPException:
        raise
    except Exception as exc:  # parser libraries raise many types on broken files
        log.warning("parse failed for %s: %s", name, exc)
        raise HTTPException(status_code=422, detail="could not parse file") from exc
    return pages
