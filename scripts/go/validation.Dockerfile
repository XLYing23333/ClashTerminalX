FROM debian:13-slim
RUN apt-get update && apt-get install -y --no-install-recommends qemu-system-x86 qemu-system-arm qemu-utils qemu-efi-aarch64 cloud-image-utils openssh-client curl ca-certificates python3 sudo && rm -rf /var/lib/apt/lists/*
WORKDIR /work
