ARG BASE_IMAGE=python:3.13-slim-bookworm
FROM ${BASE_IMAGE}
RUN apt-get -o Acquire::Retries=3 update \
    && apt-get -o Acquire::Retries=3 install -y --no-install-recommends gcc g++ clang libc6-dev \
    && rm -rf /var/lib/apt/lists/*
USER 65532:65532
