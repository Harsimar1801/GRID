FROM python:3.13-slim-bookworm@sha256:f0fa218d5b06f9b9235024fa061cde2cb141f726de52134471053d2d9b5324a3
COPY requirements.txt /opt/grid/requirements.txt
RUN python3 -I -m pip install --no-cache-dir --disable-pip-version-check --only-binary=:all: --require-hashes -r /opt/grid/requirements.txt
USER 65532:65532
