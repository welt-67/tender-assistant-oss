"""Render the fictional Musterfeld Brandschutztechnik evaluation set (fixtures/eval/brandschutz) into real files.

Templates use dates relative to the run date, so the set never goes stale:
  {{date:+35}}            -> 21.01.2027
  {{datetime:+35@11:00}}  -> 21.01.2027, 11:00 Uhr
  {{iso:+35@11:00}}       -> 2027-01-21T11:00:00+01:00   (expected values)
  {{isodate:+35}}         -> 2027-01-21
  {{year:-1}}             -> 2025
  {{c:vatId}}             -> company.json value (company, then extra)

Output (default build/eval/brandschutz): library/*.pdf|.txt, tenders/<notice>/Vergabeunterlagen.pdf|.docx|.txt,
expected.json, company.json. Every page carries a "MUSTER – fiktiv" mark; nothing here is a real certificate.

Usage: python3 scripts/eval/generate.py [--out DIR] [--today YYYY-MM-DD]   (needs reportlab and python-docx,
see sidecar/requirements-dev.txt)
"""

import argparse
import datetime as dt
import json
import pathlib
import re
import shutil
import textwrap
from zoneinfo import ZoneInfo

ROOT = pathlib.Path(__file__).resolve().parents[2]
SRC = ROOT / "fixtures" / "eval" / "brandschutz"
BERLIN = ZoneInfo("Europe/Berlin")
MARK = "MUSTER – fiktives Testdokument für die Evaluation, kein echtes Dokument"
TOKEN = re.compile(r"\{\{(\w+):([^}@]+)(?:@(\d{1,2}:\d{2}))?\}\}")


def resolver(today: dt.date, company: dict):
    values = {**company["extra"], **{k: str(v) for k, v in company["company"].items()}}

    def sub(m: re.Match) -> str:
        kind, arg, clock = m.group(1), m.group(2), m.group(3)
        if kind == "c":
            return values[arg]
        n = int(arg)
        if kind == "year":
            return str(today.year + n)
        day = today + dt.timedelta(days=n)
        if kind == "date":
            return day.strftime("%d.%m.%Y")
        if kind == "datetime":
            return day.strftime("%d.%m.%Y") + f", {clock} Uhr"
        if kind == "isodate":
            return day.isoformat()
        if kind == "iso":
            h, mi = map(int, (clock or "23:59").split(":"))
            return dt.datetime(day.year, day.month, day.day, h, mi, tzinfo=BERLIN).isoformat()
        raise ValueError(f"unknown placeholder {m.group(0)}")

    return lambda s: TOKEN.sub(sub, s)


def write_pdf(text: str, path: pathlib.Path, title: str) -> None:
    from reportlab.lib.pagesizes import A4
    from reportlab.pdfgen import canvas

    c = canvas.Canvas(str(path), pagesize=A4, invariant=1)
    c.setTitle(title + " (MUSTER, fiktiv)")
    width, height = A4
    for page in text.split("\f"):
        y = height - 60
        c.setFont("Helvetica", 10)
        for line in page.strip("\n").splitlines():
            for part in textwrap.wrap(line, 115) or [""]:
                c.drawString(50, y, part)
                y -= 14
        c.drawString(50, 30, MARK)
        c.saveState()
        c.setFillGray(0.85)
        c.setFont("Helvetica-Bold", 80)
        c.translate(width / 2, height / 2)
        c.rotate(45)
        c.drawCentredString(0, 0, "MUSTER")
        c.restoreState()
        c.showPage()
    c.save()


def write_docx(text: str, path: pathlib.Path) -> None:
    from docx import Document
    from docx.enum.text import WD_BREAK

    d = Document()
    d.core_properties.title = "MUSTER (fiktiv)"
    d.sections[0].header.paragraphs[0].text = MARK
    pages = text.split("\f")
    for i, page in enumerate(pages):
        for line in page.strip("\n").splitlines():
            d.add_paragraph(line)
        d.add_paragraph(MARK)
        if i < len(pages) - 1:
            d.add_paragraph().add_run().add_break(WD_BREAK.PAGE)
    d.save(str(path))


def with_marks(text: str) -> str:
    return "\f".join(p.rstrip("\n") + "\n\n" + MARK + "\n" for p in text.split("\f"))


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", default=str(ROOT / "build" / "eval" / "brandschutz"))
    ap.add_argument("--today", default=dt.date.today().isoformat())
    args = ap.parse_args()
    today = dt.date.fromisoformat(args.today)
    out = pathlib.Path(args.out)
    if out.exists():
        shutil.rmtree(out)
    company = json.loads((SRC / "company.json").read_text(encoding="utf-8"))
    render = resolver(today, company)
    expected = json.loads(render((SRC / "expected.json").read_text(encoding="utf-8")))
    expected["generatedFor"] = today.isoformat()

    lib = out / "library"
    lib.mkdir(parents=True)
    for t in sorted((SRC / "templates" / "library").glob("*.txt")):
        text = with_marks(render(t.read_text(encoding="utf-8")))
        (lib / t.name).write_text(text, encoding="utf-8")
        write_pdf(text, lib / (t.stem + ".pdf"), t.stem)

    formats = {t["notice"]: t["format"] for t in expected["tenders"]}
    for t in sorted((SRC / "templates" / "tenders").glob("*/Vergabeunterlagen.txt")):
        notice = t.parent.name
        dst = out / "tenders" / notice
        dst.mkdir(parents=True)
        text = with_marks(render(t.read_text(encoding="utf-8")))
        (dst / t.name).write_text(text, encoding="utf-8")
        if formats.get(notice) == "docx":
            write_docx(text, dst / "Vergabeunterlagen.docx")
        else:
            write_pdf(text, dst / "Vergabeunterlagen.pdf", notice + " Vergabeunterlagen")

    (out / "expected.json").write_text(json.dumps(expected, ensure_ascii=False, indent=2), encoding="utf-8")
    shutil.copy(SRC / "company.json", out / "company.json")
    shutil.copytree(SRC / "notices", out / "notices")
    print(f"wrote {out} for {today}")


if __name__ == "__main__":
    main()
