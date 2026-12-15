FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
    qemu-system-x86 qemu-system-data ovmf ca-certificates \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /images
ENV QEMU_VNC=0.0.0.0:0
EXPOSE 5900
ENTRYPOINT ["bash", "/images/run.sh"]
