FROM golang:1.26-bookworm AS go

FROM python:3.13-slim
COPY --from=go /usr/local/go /usr/local/go
ENV PATH=/usr/local/go/bin:/root/go/bin:$PATH GOPATH=/go GOTOOLCHAIN=local
COPY sidecar/requirements.txt sidecar/requirements-dev.txt /tmp/requirements/
RUN pip install --no-cache-dir -r /tmp/requirements/requirements-dev.txt diff-cover==12.0.0
WORKDIR /src
