ARG BASE_IMAGE=debian:12
FROM ${BASE_IMAGE}
ENV container=docker
RUN if command -v apt-get >/dev/null; then \
      . /etc/os-release; \
      if [ "$ID" = debian ] && { [ "$VERSION_ID" = 10 ] || [ "$VERSION_ID" = 11 ]; }; then \
        cp /etc/apt/sources.list /etc/apt/sources.list.xnv-test-original; \
        sed -i -e 's#http://deb.debian.org/debian#http://archive.debian.org/debian#g' -e 's#http://security.debian.org/debian-security#http://archive.debian.org/debian-security#g' -e 's/^deb /deb [check-valid-until=no] /' /etc/apt/sources.list; \
      fi; \
      apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y systemd systemd-sysv curl ca-certificates util-linux procps; \
      if [ -f /etc/apt/sources.list.xnv-test-original ]; then mv /etc/apt/sources.list.xnv-test-original /etc/apt/sources.list; fi; \
    else dnf -y install systemd ca-certificates util-linux procps-ng && \
      { command -v curl >/dev/null || dnf -y install curl; }; fi
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
