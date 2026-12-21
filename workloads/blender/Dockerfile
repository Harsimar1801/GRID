FROM python:3.13-slim-bookworm
RUN apt-get -o Acquire::Retries=3 update \
    && apt-get -o Acquire::Retries=3 install -y --no-install-recommends blender \
    && rm -rf /var/lib/apt/lists/*
USER 65532:65532
