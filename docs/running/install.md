# Install

From source: `go install github.com/szymonrychu/any-skills/cmd/any-skills@latest`.

Each release also publishes one zip per platform (linux, darwin and windows on amd64 and arm64) and `checksums.txt` (SHA256) on the [releases page](https://github.com/szymonrychu/any-skills/releases). A zip holds the binary (`any-skills`, `any-skills.exe` on Windows), `LICENSE`, `README.md` and `THIRD_PARTY_NOTICES/`. Replace the version and platform:

```sh
version=0.1.0
platform=linux_amd64
base=https://github.com/szymonrychu/any-skills/releases/download/v$version
curl -fsSLO "$base/any-skills_${version}_${platform}.zip"
curl -fsSLO "$base/checksums.txt"
sha256sum --check --ignore-missing checksums.txt   # shasum -a 256 --check --ignore-missing on macOS
unzip "any-skills_${version}_${platform}.zip" -d any-skills-$version
install -m 0755 any-skills-$version/any-skills ~/.local/bin/any-skills
any-skills version
```

The binary needs no cgo and no runtime. The container image is `ghcr.io/szymonrychu/any-skills:<version>`; see [service](service.md).

Next: [pick a mode](README.md).
