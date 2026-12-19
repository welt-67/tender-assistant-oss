import io
import pathlib

import docx
from fastapi.testclient import TestClient

from app.main import app

client = TestClient(app)
FIXTURE = pathlib.Path(__file__).resolve().parents[2] / "fixtures/documents/DEMO-2027-BMA-014/Vergabeunterlagen.pdf"


def test_health():
    assert client.get("/health").json()["status"] == "Healthy"


def test_parse_pdf_pages_and_text():
    r = client.post("/parse", files={"file": ("Vergabeunterlagen.pdf", FIXTURE.read_bytes(), "application/pdf")})
    assert r.status_code == 200
    pages = r.json()["pages"]
    assert [p["page"] for p in pages] == [1, 2, 3, 4]
    assert "Ende der Angebotsfrist: 22.01.2027, 10:00 Uhr" in pages[0]["text"]
    assert "DIN 14675" in pages[1]["text"]


def test_parse_docx():
    d = docx.Document()
    d.add_paragraph("Bindefrist: 31.03.2027")
    t = d.add_table(rows=1, cols=2)
    t.rows[0].cells[0].text = "Formblatt 124"
    t.rows[0].cells[1].text = "Eigenerklärung"
    buf = io.BytesIO()
    d.save(buf)
    r = client.post("/parse", files={"file": ("a.docx", buf.getvalue(), "application/octet-stream")})
    assert r.status_code == 200
    text = r.json()["pages"][0]["text"]
    assert "Bindefrist" in text and "Formblatt 124 | Eigenerklärung" in text


def test_unsupported_type():
    r = client.post("/parse", files={"file": ("a.exe", b"MZ", "application/octet-stream")})
    assert r.status_code == 415


def test_broken_pdf():
    r = client.post("/parse", files={"file": ("a.pdf", b"not a pdf", "application/pdf")})
    assert r.status_code == 422
