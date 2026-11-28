# Test stream generator: ffmpeg (clip generation) + TSDuck (cue insertion, SRT output).
FROM ubuntu:24.04

ARG TARGETARCH
ARG TSDUCK_VERSION=3.45-4798

ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg fonts-dejavu-core \
 && curl -fsSL -o /tmp/tsduck.deb \
      "https://github.com/tsduck/tsduck/releases/download/v${TSDUCK_VERSION}/tsduck_${TSDUCK_VERSION}.ubuntu24_${TARGETARCH}.deb" \
 && apt-get install -y --no-install-recommends /tmp/tsduck.deb \
 && rm -rf /tmp/tsduck.deb /var/lib/apt/lists/* \
 && tsversion --version=short

WORKDIR /stream
COPY *.sh /stream/
RUN chmod +x /stream/*.sh

ENTRYPOINT ["/stream/serve.sh"]
