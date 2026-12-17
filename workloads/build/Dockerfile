ARG BASE_IMAGE=python:3.13-slim-bookworm
FROM ${BASE_IMAGE}
# Review the resulting local image ID before approving a profile. Only the
# administrator builds this image. No submitted project enters this context.
RUN apt-get -o Acquire::Retries=3 update \
    && apt-get -o Acquire::Retries=3 install -y --no-install-recommends \
       cmake build-essential openjdk-17-jdk-headless gradle maven \
       libmaven-compiler-plugin-java libmaven-jar-plugin-java \
       libmaven-resources-plugin-java golang-go nodejs \
    && rm -rf /var/lib/apt/lists/*
# Debian's plexus-compiler-api POM imports the JUnit BOM even when the
# project contains no tests. Supply that metadata before going offline.
RUN apt-get -o Acquire::Retries=3 update \
    && apt-get -o Acquire::Retries=3 install -y --no-install-recommends junit5 \
    && rm -rf /var/lib/apt/lists/*
USER 65532:65532
