# The image of a release, built by scripts/image.sh with bin/release as its
# context: the same binaries as in the packages. It runs as root, so that a data
# directory bind-mounted from the host works whoever owns it, as on most NAS.
# Alpine rather than distroless: hosted platforms such as Railway need /bin/sh
# for remote commands like `atoll setup-link`.
FROM alpine:3
ARG TARGETARCH
ARG VERSION
RUN apk add --no-cache ca-certificates
LABEL org.opencontainers.image.title="Atoll" \
	org.opencontainers.image.description="Your own instance of Atoll, a decentralized social network." \
	org.opencontainers.image.url="https://atoll.land" \
	org.opencontainers.image.source="https://github.com/jysperm/Atoll" \
	org.opencontainers.image.licenses="MPL-2.0" \
	org.opencontainers.image.version="${VERSION}"
COPY --chmod=755 atoll-linux-${TARGETARCH} /usr/bin/atoll
ENV ATOLL_DATA=/data ATOLL_MANAGED_BY=docker
VOLUME /data
EXPOSE 80 443
ENTRYPOINT ["/usr/bin/atoll"]
