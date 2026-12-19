FROM ubuntu:24.04
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends nfs-ganesha nfs-ganesha-vfs && rm -rf /var/lib/apt/lists/*
COPY ganesha.conf /etc/ganesha/ganesha.conf
COPY nfs-entrypoint.sh /entrypoint.sh
EXPOSE 2049
ENTRYPOINT ["/bin/sh", "/entrypoint.sh"]
