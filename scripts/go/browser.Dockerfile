FROM debian:13-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates util-linux python3 python3-selenium chromium chromium-driver fonts-noto-cjk libglib2.0-bin gsettings-desktop-schemas dconf-gsettings-backend dbus && rm -rf /var/lib/apt/lists/*
WORKDIR /work
