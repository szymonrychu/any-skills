# Install

From source: `go install github.com/szymonrychu/any-sdd/cmd/any-sdd@latest`.

Each release also publishes one zip per platform (linux, darwin and windows on amd64 and arm64) and `checksums.txt` (SHA256) on the [releases page](https://github.com/szymonrychu/any-sdd/releases). A zip holds the binary (`any-sdd`, `any-sdd.exe` on Windows), `LICENSE`, `README.md` and `THIRD_PARTY_NOTICES/`. Replace the version and platform:

```sh
version=0.1.0
platform=linux_amd64
base=https://github.com/szymonrychu/any-sdd/releases/download/v$version
curl -fsSLO "$base/any-sdd_${version}_${platform}.zip"
curl -fsSLO "$base/checksums.txt"
sha256sum --check --ignore-missing checksums.txt   # shasum -a 256 --check --ignore-missing on macOS
unzip "any-sdd_${version}_${platform}.zip" -d any-sdd-$version
install -m 0755 any-sdd-$version/any-sdd ~/.local/bin/any-sdd
any-sdd version
```

The binary needs no cgo and no runtime. The container image is `ghcr.io/szymonrychu/any-sdd:<version>`; see [service](service.md).

Next: [pick a mode](README.md).
