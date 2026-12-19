from __future__ import annotations

import logging
import os

from fastapi import FastAPI
from opentelemetry import metrics, trace

meter = metrics.get_meter("tender-assistant/parser")
tracer = trace.get_tracer("tender-assistant/parser")
parse_duration = meter.create_histogram("parser.duration", unit="s", description="Time to turn one file into page texts")
parse_pages = meter.create_counter("parser.pages", unit="{page}", description="Pages returned by the parser")
parse_bytes = meter.create_histogram("parser.bytes", unit="By", description="Size of uploaded files")
empty_pages = meter.create_counter("parser.empty_pages", unit="{page}", description="Pages without a text layer, i.e. OCR candidates")


def setup(app: FastAPI) -> None:
    if os.environ.get("OTEL_ENABLED") != "true":
        return
    from opentelemetry.exporter.otlp.proto.http.log_exporter import OTLPLogExporter
    from opentelemetry.exporter.otlp.proto.http.metric_exporter import OTLPMetricExporter
    from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
    from opentelemetry.instrumentation.fastapi import FastAPIInstrumentor
    from opentelemetry.instrumentation.logging.handler import LoggingHandler
    from opentelemetry.logs import set_logger_provider
    from opentelemetry.sdk.logs import LoggerProvider
    from opentelemetry.sdk.logs.export import BatchLogRecordProcessor
    from opentelemetry.sdk.metrics import MeterProvider
    from opentelemetry.sdk.metrics.export import PeriodicExportingMetricReader
    from opentelemetry.sdk.resources import Resource
    from opentelemetry.sdk.trace import TracerProvider
    from opentelemetry.sdk.trace.export import BatchSpanProcessor

    resource = Resource.create({
        "service.name": os.environ.get("OTEL_SERVICE_NAME", "tender-sidecar"),
        "project": os.environ.get("PROJECT_NAME", "tender-assistant"),
    })
    tp = TracerProvider(resource=resource)
    tp.add_span_processor(BatchSpanProcessor(OTLPSpanExporter()))
    trace.set_tracer_provider(tp)
    metrics.set_meter_provider(MeterProvider(resource=resource, metric_readers=[PeriodicExportingMetricReader(OTLPMetricExporter())]))
    lp = LoggerProvider(resource=resource)
    lp.add_log_record_processor(BatchLogRecordProcessor(OTLPLogExporter()))
    set_logger_provider(lp)
    logging.getLogger().addHandler(LoggingHandler(level=logging.INFO, logger_provider=lp))
    FastAPIInstrumentor.instrument_app(app, excluded_urls="health")
