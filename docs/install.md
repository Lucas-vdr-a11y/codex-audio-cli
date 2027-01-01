# Install

`codex-audio` is a single static binary for macOS, Linux and Windows (`amd64` and `arm64`). It
needs no runtime, no package manager and no third-party modules. After installing the binary
you also need a ChatGPT-mode Codex login on the machine — see [authentication.md](authentication.md).

There are three ways to install it: run the installer script, download a release archive
yourself, or build from source.

---

## 1. Installer script (macOS and Linux)

```sh
curl -fsSL https://raw.githubusercontent.com/Lucas-vdr-a11y/codex-audio-cli/main/scripts/install.sh | bash
```

or from a checkout:

```sh
./scripts/install.sh [--version <tag>] [--dir <directory>]
```

What it does: detects OS and architecture, downloads the matching release archive and
`checksums.txt`, verifies the sha256, unpacks the `codex-audio` binary into the install
directory (default `~/.local/bin`) and prints the installed version. If the install directory
is not on your `PATH`, it tells you the line to add.

| Option | Environment | Default |
|---|---|---|
| `--version <tag>` | `CODEX_AUDIO_VERSION` | latest published release |
| `--dir <path>` | `CODEX_AUDIO_INSTALL_DIR` | `~/.local/bin` |
| — | `CODEX_AUDIO_REPO` | `Lucas-vdr-a11y/codex-audio-cli` |
| — | `GITHUB_TOKEN` | only needed while the repository is private |

The script needs `curl` or `wget`, and one of `sha256sum`, `shasum` or `openssl`.

### Windows (PowerShell 5.1 or 7+)

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1
# or from the web:
irm https://raw.githubusercontent.com/Lucas-vdr-a11y/codex-audio-cli/main/scripts/install.ps1 | iex
```

Parameters: `-Version <tag>`, `-Dir <path>` (default `%LOCALAPPDATA%\Programs\codex-audio`),
`-Repo <owner/repo>`. The script downloads the archive for your architecture, verifies its
sha256 against `checksums.txt`, installs `codex-audio.exe` and adds the install directory to
your user `PATH` (open a new terminal afterwards).

---

## 2. Manual release download

Releases are published on GitHub from `v*` tags. Each release carries one archive per
platform and a `checksums.txt`:

```
codex-audio_darwin_amd64.tar.gz
codex-audio_darwin_arm64.tar.gz
codex-audio_linux_amd64.tar.gz
codex-audio_linux_arm64.tar.gz
codex-audio_windows_amd64.zip
codex-audio_windows_arm64.zip
checksums.txt
```

Each archive contains the `codex-audio` binary (`.exe` on Windows), `README.md` and `LICENSE`.

### macOS

```sh
# arm64 on Apple Silicon, amd64 on Intel
uname -m                         # arm64 or x86_64
asset=codex-audio_darwin_arm64.tar.gz
tag=v0.1.0                       # or the tag from the releases page
base=https://github.com/Lucas-vdr-a11y/codex-audio-cli/releases/download/$tag

curl -fsSL -O "$base/$asset" -O "$base/checksums.txt"
grep "$asset" checksums.txt | shasum -a 256 -c -
tar -xzf "$asset"
sudo install -m 0755 codex-audio /usr/local/bin/codex-audio
```

If the archive came through a browser and macOS quarantines the binary:

```sh
xattr -d com.apple.quarantine /usr/local/bin/codex-audio
```

Without `sudo`, install to a user directory and put it on `PATH`:

```sh
mkdir -p ~/.local/bin
install -m 0755 codex-audio ~/.local/bin/codex-audio
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc
source ~/.zshrc
```

### Linux

```sh
uname -m                         # aarch64 or x86_64
asset=codex-audio_linux_amd64.tar.gz
tag=v0.1.0
base=https://github.com/Lucas-vdr-a11y/codex-audio-cli/releases/download/$tag

curl -fsSLO "$base/$asset" -O "$base/checksums.txt"
grep "$asset" checksums.txt | sha256sum -c -
tar -xzf "$asset"
sudo install -m 0755 codex-audio /usr/local/bin/codex-audio

# or, without sudo:
mkdir -p ~/.local/bin
install -m 0755 codex-audio ~/.local/bin/codex-audio
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc
source ~/.bashrc
```

### Windows

1. Download `codex-audio_windows_amd64.zip` (or `codex-audio_windows_arm64.zip` on Windows on
   ARM) and `checksums.txt` from the release.
2. Verify and unpack in PowerShell:

   ```powershell
   Get-FileHash .\codex-audio_windows_amd64.zip -Algorithm SHA256
   Expand-Archive .\codex-audio_windows_amd64.zip -DestinationPath $env:LOCALAPPDATA\Programs\codex-audio
   ```

3. Add that folder to your user `PATH` (open a new terminal afterwards):

   ```powershell
   $dir = "$env:LOCALAPPDATA\Programs\codex-audio"
   [Environment]::SetEnvironmentVariable(
     "Path",
     [Environment]::GetEnvironmentVariable("Path", "User") + ";" + $dir,
     "User"
   )
   ```

The `Makefile` targets assume Git Bash or WSL on Windows — plain `go build ./cmd/codex-audio`
works in any shell.

---

## 3. Build from source

Requirements: Go **1.24** or newer (the repository has no third-party dependencies, so the build
works offline after the initial module download), and `git`.

```sh
git clone https://github.com/Lucas-vdr-a11y/codex-audio-cli.git
cd codex-audio-cli

make build            # -> bin/codex-audio (ldflags inject version/commit/date)
# or:
go build -trimpath -o bin/codex-audio ./cmd/codex-audio
```

Install into `$GOBIN` (or `$GOPATH/bin`, normally already on `PATH`):

```sh
make install
# or:
go install github.com/Lucas-vdr-a11y/codex-audio-cli/cmd/codex-audio@latest
```

### Cross-compile every platform

```sh
make dist
# -> dist/codex-audio_{darwin,linux,windows}_{amd64,arm64} (.exe for windows)
```

This sets `CGO_ENABLED=0` and produces static binaries. Use it to test the Windows or Linux
binary from a macOS/Linux machine.

### Build targets

| Target | What it does |
|---|---|
| `make build` | build `bin/codex-audio` for this platform |
| `make install` | `go install` into `$GOBIN` / `$GOPATH/bin` |
| `make test` | `go test ./...` |
| `make test-race` | race detector |
| `make lint` | `gofmt` check + `go vet` |
| `make smoke` | build + contract smoke checks on the binary |
| `make dist` | cross-compile all six targets |
| `make clean` | remove `bin/`, `dist/`, coverage output |

---

## 4. Verify the installation

```sh
codex-audio --version
codex-audio --help
codex-audio capabilities --json > /dev/null && echo "capabilities ok"
codex-audio auth status --json
```

`codex-audio auth status --json` exits `0` when usable credentials were found and `4` when the
auth file is missing, expired or invalid. It never prints token values.

On Windows:

```powershell
codex-audio --version
codex-audio capabilities --json | Out-Null
codex-audio auth status --json
```

---

## 5. Prerequisites on the machine

- **Codex login.** `codex-audio` reads `~/.codex/auth.json` (Windows:
  `%USERPROFILE%\.codex\auth.json`). If you use Codex on this machine you already have it. If
  not, install the Codex CLI and run `codex login` (or `codex login --device-auth` on a headless
  machine). An OpenAI API key is not used and is rejected by the Sound backend.
- **ChatGPT plan.** Sound is available on all paid ChatGPT plans from Go; ChatGPT Work needs
  higher reasoning (not Instant).
- **Network.** The CLI talks to `chatgpt.com` over HTTPS. No proxy configuration is built in;
  use the standard `HTTPS_PROXY` environment variable of your OS/tooling if you need one. (Verify
  proxy support against the binary before relying on it.)

No running Codex process or session is required.

---

## 6. Updating and uninstalling

- **Installer script:** run it again (pass `--version <tag>` to pin a release).
- **Manual install / source install:** replace the binary with the new release archive, or
  `git pull && make build` (or `go install …@latest`).
- **Uninstall:** remove the binary from `PATH`, and optionally the CLI's own config/state
  directory `~/.config/codex-audio` (`$CODEX_AUDIO_HOME`). Do not delete `~/.codex/auth.json`
  unless you mean to log Codex out.

---

## 7. Next steps

- [authentication.md](authentication.md) — how login, token refresh and secret handling work.
- [usage.md](usage.md) — every command, flag and example.
- [troubleshooting.md](troubleshooting.md) — when something goes wrong.
- [../SKILL.md](../SKILL.md) — the agent-oriented guide.
