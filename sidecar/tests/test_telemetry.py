import pathlib

from fastapi.testclient import TestClient
from opentelemetry import metrics
from opentelemetry.sdk.metrics import MeterProvider
from opentelemetry.sdk.metrics.export import InMemoryMetricReader

from app.main import app

reader = InMemoryMetricReader()
metrics.set_meter_provider(MeterProvider(metric_readers=[reader]))
FIXTURE = pathlib.Path(__file__).resolve().parents[2] / "fixtures/documents/DEMO-2027-BMA-014/Vergabeunterlagen.pdf"


def points(name):
    data = reader.get_metrics_data()
    return [
        p
        for rm in data.resource_metrics
        for sm in rm.scope_metrics
        for m in sm.metrics
        if m.name == name
        for p in m.data.data_points
    ]


def test_parse_records_pages_duration_and_outcome():
    client = TestClient(app)
    assert client.post("/parse", files={"file": ("a.pdf", FIXTURE.read_bytes(), "application/pdf")}).status_code == 200
    assert client.post("/parse", files={"file": ("a.xyz", b"x", "text/plain")}).status_code == 415
    pages = points("parser.pages")
    assert sum(p.value for p in pages if p.attributes["format"] == "pdf") >= 4
    outcomes = {p.attributes["outcome"] for p in points("parser.duration")}
    assert {"ok", "415"} <= outcomes
