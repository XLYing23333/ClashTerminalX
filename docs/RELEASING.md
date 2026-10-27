# Releasing ClashTerminalX

1. Update `internal/app/VERSION`. When changing the bundled core, update `packaging/mihomo-version` and verify the official asset SHA256 values in `packaging/assets.sha256`.
2. Run `bash scripts/go/run-remote.sh` in a prepared build environment. The script runs unit tests, race checks, vet, and builds both architectures. It does not rewrite dependency manifests.
3. Run `bash scripts/go/container-check.sh` to verify Debian/Ubuntu package installation, lifecycle commands, and removal in disposable containers. Optional browser and VM checks are available under `scripts/go/`.
4. Complete an isolated live acceptance check. Verify portable execution from another working directory, DIRECT hot reload, a real core update, and HTTP 204 connectivity through the instance's proxy. Stop the test instance and remove private subscription data afterwards.
5. Record actual outcomes in `build/evidence/acceptance.json`: `version` must match `internal/app/VERSION`; `checks` maps `unit`, `race`, `vet`, `deb-install`, `portable`, `direct-reload`, `core-update`, and `wget-204` to booleans. Include timestamps and the tested platform. Never include subscription credentials. Mark untested architectures explicitly.
6. Run `bash scripts/go/export-release.sh`. It requires successful acceptance results, creates an allowlisted source archive, removes stale output from `dist/`, and writes `SHA256SUMS`.
7. Verify with `cd dist && sha256sum -c SHA256SUMS`, then upload the six files to the matching GitHub Release.

Release assets:

- `clashtx_VERSION_amd64.deb`
- `clashtx_VERSION_arm64.deb`
- `clashtx_VERSION_linux_amd64.tar.gz`
- `clashtx_VERSION_linux_arm64.tar.gz`
- `clashtx_VERSION_source.tar.gz`
- `SHA256SUMS`

Test evidence, screenshots, caches, and build logs belong outside `dist/`. Only report runtime acceptance for architectures actually executed.
