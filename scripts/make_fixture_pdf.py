"""Render fixtures/documents/**/Vergabeunterlagen.txt and fixtures/library/*.txt into PDFs (form feed = new page).

Usage: python3 scripts/make_fixture_pdf.py   (needs reportlab, see sidecar/requirements-dev.txt)
"""

import pathlib
import textwrap

from reportlab.lib.pagesizes import A4
from reportlab.pdfgen import canvas

FIXTURES = pathlib.Path(__file__).resolve().parent.parent / "fixtures"
ROOT = FIXTURES / "documents"


def render(txt: pathlib.Path) -> None:
    pdf = txt.with_suffix(".pdf")
    c = canvas.Canvas(str(pdf), pagesize=A4, invariant=1)
    library = txt.parent.name == "library"
    c.setTitle((txt.stem if library else txt.parent.name + " Vergabeunterlagen") + " (fiktiv)")
    width, height = A4
    for page in txt.read_text(encoding="utf-8").split("\f"):
        y = height - 60
        c.setFont("Helvetica", 10)
        for line in page.strip("\n").splitlines():
            for part in textwrap.wrap(line, 115) or [""]:
                c.drawString(50, y, part)
                y -= 14
        c.drawString(50, 30, "FIKTIVES BEISPIEL – " + ("kein echtes Dokument" if library else "keine echte Ausschreibung"))
        c.showPage()
    c.save()
    print("wrote", pdf)


for t in sorted(ROOT.glob("*/Vergabeunterlagen.txt")) + sorted((FIXTURES / "library").glob("*.txt")):
    render(t)
