# Niner

**One local API for your coding tools, with a choice of models behind it.**

Point your editor and CLI at Niner once. Give them a model name like `coding`, then change which providers handle those requests from the dashboard. The Go binary includes the Svelte dashboard and uses SQLite by default.

[Windows](#windows) · [macOS](#macos) · [Linux](#linux) · [Android](#android) · [Docker](#docker) · [Updates](#updating-niner) · [Build from source](#build-from-source) · [Releases](https://github.com/ilystack/niner/releases)

## How routing works

Suppose you have a subscription, a metered API key, and a local model. In **Combo & Routing**, create a combo named `coding`, choose sequential fallback, and put the models in your preferred order.

```text
Editor / CLI  ──►  Niner  ──►  coding
                               1. Subscription model
                               2. Metered API model
                               3. Local model
```

If the first model hits a rate limit, Niner can try the next eligible model. Put the local model ahead of the metered one if you prefer to avoid paid requests. Only include providers you're comfortable sending the request to. A fallback can incur charges, and a combo can still fail if every candidate is unavailable.

| Dashboard | What you can do |
| --- | --- |
| **Providers & Endpoints** | Connect provider accounts with OAuth or API keys, or add a compatible endpoint. |
| **Combo & Routing** | Set a fallback order, rotate requests across models, or keep related requests on the same model. |
| **Endpoint & Key** | Issue separate keys for tools and limit which models each key can use. |
| **Token Saver** | Use RTK to shorten repetitive tool output such as Git logs. Savings depend on the input. |
| **Usage & Analytics** | Inspect request logs, token usage, and compression results. |
| **Quota Tracker** and **Model Breakers** | Check reported quotas and see which failing models are temporarily paused. |

## Installation

Choose one method. The native installers download a binary from [GitHub Releases](https://github.com/ilystack/niner/releases/latest). Go and Bun are only needed when compiling locally. The launch commands below bind Niner to your device at [127.0.0.1:20130](http://127.0.0.1:20130).

### Windows

Use **64-bit PowerShell** on an Intel or AMD PC. The [installer](./install.ps1) writes to `%LOCALAPPDATA%\niner` and adds it to your user PATH. No administrator access is required.

```powershell
Invoke-RestMethod https://raw.githubusercontent.com/ilystack/niner/main/install.ps1 | Invoke-Expression
```

Open a new PowerShell window and run the gateway.

```powershell
$env:HOST = '127.0.0.1'
niner
```

The optional `niner-tray-windows-amd64.exe` download adds system tray controls for the gateway.

### macOS

The [installer](./install.sh) detects Apple Silicon and Intel Macs. It may ask for your password to install into `/usr/local/bin`.

```bash
curl -fsSL https://raw.githubusercontent.com/ilystack/niner/main/install.sh | bash
HOST=127.0.0.1 niner
```

### Linux

Use the same installer on x86-64 PCs, VPS hosts, and ARM64 devices such as a Raspberry Pi running a 64-bit OS. These commands install under your home directory without sudo.

```bash
mkdir -p "$HOME/.local/bin"
curl -fsSL https://raw.githubusercontent.com/ilystack/niner/main/install.sh | BINDIR="$HOME/.local/bin" bash
export PATH="$HOME/.local/bin:$PATH"
HOST=127.0.0.1 niner
```

Add the `export PATH` line to your shell profile if needed. For the dedicated Linux x86-64 no-AVX build, replace `install.sh` with `install-noavx.sh` above.

**On a VPS**, leave the gateway running and open a tunnel from your own computer. Replace `user@server` with your SSH login.

```bash
ssh -N -L 20130:127.0.0.1:20130 user@server
```

Open the same local dashboard URL on your computer while the tunnel is active.

### Android

On an **ARM64** phone or tablet, run the Android binary inside Termux. Keep the Termux session running while using the dashboard in your mobile browser.

```bash
pkg install curl
curl -fL https://github.com/ilystack/niner/releases/latest/download/niner-android-arm64 -o "$PREFIX/bin/niner"
chmod +x "$PREFIX/bin/niner"
HOST=127.0.0.1 niner
```

### Manual downloads

Choose the file for your operating system from [Releases](https://github.com/ilystack/niner/releases). Compare its SHA-256 hash with `SHA256SUMS.txt` from the same release before running it.

| Device | Gateway file |
| --- | --- |
| Windows x64 | `niner-windows-amd64.exe` |
| Mac with Apple Silicon | `niner-darwin-arm64` |
| Intel Mac | `niner-darwin-amd64` |
| Linux x86-64 | `niner-linux-amd64` or `niner-linux-amd64-noavx` |
| Linux ARM64 | `niner-linux-arm64` |
| Android ARM64 | `niner-android-arm64` |

On Windows, rename the file to `niner.exe` and run `.\niner.exe` from its folder. On macOS or Linux, rename it to `niner`, run `chmod +x ./niner`, then `HOST=127.0.0.1 ./niner`.

### Docker

Niner uses SQLite by default. Both Docker Run and Docker Compose run Niner in a single container. The examples below store the database at `/data/db/data.sqlite` in a persistent volume. No separate database server is required.

With Git and Docker installed, build the image from this fork. The [Dockerfile](./Dockerfile) builds both the dashboard and the gateway. The Go version below comes from the `toolchain` line in [go.mod](./go.mod).

```sh
git clone https://github.com/ilystack/niner.git
cd niner
docker build --build-arg GO_VERSION=1.27.5 -t niner:local .
```

Create a local `.env` file in the repository root. Replace the example password before starting the container. Keep this file private.

```dotenv
GO_VERSION=1.27.5
INITIAL_PASSWORD=replace-with-a-long-random-password
```

Run the image with a persistent volume and a port accessible only from the host.

```sh
docker run -d --name niner --restart unless-stopped --env-file .env -e DATA_DIR=/data -p 127.0.0.1:20130:20130 -v niner-data:/data niner:local
docker logs -f niner
```

Press Ctrl+C to leave the logs. Use `docker stop niner` and `docker start niner` to manage the container.

#### Docker Compose

For Compose, clone the repository and create the same `.env` file above. The [root Compose file](./docker-compose.yml) builds the image, requires `GO_VERSION` and `INITIAL_PASSWORD`, and publishes the gateway on localhost. Set a unique password even when upgrading an existing volume. A stored dashboard password takes precedence.

```sh
docker compose up -d --build
docker compose logs -f niner
```

Use `docker compose down` to stop and remove the container. Compose keeps its project-scoped data volume by default. Switching between Compose and `docker run` creates separate data volumes unless you explicitly reuse one.

#### Prebuilt Docker images

The [release workflow](./.github/workflows/release.yml) publishes Linux AMD64 and ARM64 images to GitHub Container Registry. Stable releases use `ghcr.io/ilystack/niner:latest`, prereleases use `:exp`, and each release also gets its Git tag. Check [the package](https://github.com/ilystack/niner/pkgs/container/niner) for available tags. Releases before image publishing was added, including v1.0.1, require a local build.

GHCR creates private packages by default. After the first publish, maintainers must set [package visibility](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility) to public for anonymous pulls.

For a new SQLite deployment using a published image, save this as `compose.yaml` in a dedicated directory. Set `INITIAL_PASSWORD` in a private `.env` beside it and run `docker compose up -d` there.

```yaml
services:
  niner:
    image: ghcr.io/ilystack/niner:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:20130:20130"
    environment:
      DATA_DIR: /data
      INITIAL_PASSWORD: ${INITIAL_PASSWORD:?Set INITIAL_PASSWORD in .env}
      NINER_INSTALL_METHOD: docker-compose
    volumes:
      - niner-data:/data
volumes:
  niner-data:
```

## Updating Niner

**Using the [root Compose file](./docker-compose.yml) on a VPS?** Run these commands on the host from your original Niner checkout on `main`. Older dashboards can still show `niner update` until you rebuild once. Keep the same Compose project name, volume and `.env`. Check that `GO_VERSION` and `INITIAL_PASSWORD` are set. The current stack binds to localhost, so use a local reverse proxy or [SSH tunnel](#linux) for remote access.

Back up your SQLite database before upgrading. Avoid `docker compose down -v` because it removes the project's data volume.

```sh
git pull --ff-only &&
  GO_VERSION="$(bash scripts/go-version.sh)" &&
  export GO_VERSION &&
  docker compose up -d --build &&
  docker compose exec niner niner version
```

This sets the Go version for the current shell after pulling. Keep `GO_VERSION` in your private `.env` in sync with `bash scripts/go-version.sh` for future sessions. If it already matches and `INITIAL_PASSWORD` is nonempty, the dashboard shortcut is sufficient.

```sh
git pull --ff-only && docker compose up -d --build
```

The sidebar shows **Update guide** for containers and source checkouts. **Copy command** copies the command for the detected installation. Run Docker commands on the host. Niner does not require access to the Docker socket. Binary replacement and automatic installation are disabled for managed deployments, including when `AUTO_UPDATE=true`. Release notifications stay enabled.

| Installation | How to update |
| --- | --- |
| Native binary | Use **Update now** or run `niner update`. |
| Single-service Compose with a registry image | Run `docker compose pull && docker compose up -d` in the Compose directory. Change a pinned tag first. |
| Docker Run | Pull the new image or rebuild `niner:local`. Recreate the container with the original volume, environment, ports and other options. Restarting the old container keeps the old image. |
| `go run` | Pull the changes, [rebuild the dashboard](#build-from-source), then restart the Go process. |

The supplied Compose files and images set `NINER_INSTALL_METHOD` automatically. For custom deployments, set it in the **container or process environment**. Use `docker-compose-build` for the repository stack, `docker-compose` for a registry-backed stack, `docker-run` for the published image, `docker-build` for the local image, or `source` for a development checkout. Use `container` for other orchestrators. Container markers alone cannot tell Niner how the host launched it. An unrecognized container gets generic guidance without a guessed command. Inspect `installation` in `GET /api/version` to verify the result.

## First request

1. Open [the dashboard](http://127.0.0.1:20130). On a fresh local install, set a password in the setup wizard. If you set `INITIAL_PASSWORD`, sign in with that password.
2. Open **Providers & Endpoints** and connect one provider. Test a model in **Playground**. This sends a real request and may use provider credits.
3. In **Endpoint & Key**, create a Niner API key for your client. Keep the provider credentials in Niner.
4. Configure your OpenAI-compatible client using these values.

| Field | Value |
| --- | --- |
| Base URL | `http://127.0.0.1:20130/v1` |
| API key | The key you created in Niner |
| Model | The exact model ID from **Models**, or a combo name you created |

To test from Bash, replace both placeholders below. The first call lists published models. The second requests a short reply.

```bash
export NINER_KEY='your-niner-api-key'
curl -fsS http://127.0.0.1:20130/v1/models -H "Authorization: Bearer $NINER_KEY"

curl -sS http://127.0.0.1:20130/v1/chat/completions \
  -H "Authorization: Bearer $NINER_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"model":"your-model-id","messages":[{"role":"user","content":"Say hello in Indonesian."}]}'
```

Niner also handles OpenAI Responses (`/v1/responses`), Anthropic Messages (`/v1/messages`), Gemini (`/v1beta/models`), and Ollama chat (`/api/chat`). Streaming, tool calls, and media support depend on the selected model and provider.

## Running Niner

For native desktop and server installs, stop the foreground process with Ctrl+C before starting the background gateway. To keep the same local binding across launches, set `HOST=127.0.0.1` in the environment used to start Niner.

| Command | Purpose |
| --- | --- |
| `niner version` | Check the installed version |
| `niner start` / `niner stop` | Start or stop the background gateway |
| `niner status` / `niner restart` | Check or restart the background gateway |
| `niner logs` | Read the background log |
| `niner doctor` | Diagnose port conflicts and data directory issues |
| `niner service install` / `niner service uninstall` | Enable or remove automatic startup |

If the dashboard won't open, check [the health endpoint](http://127.0.0.1:20130/health) first. A healthy gateway can still have an expired provider login or an exhausted quota. Check **Quota Tracker** and **Usage & Analytics** when a model request fails.

### Configuration and storage

Native builds listen on `127.0.0.1` by default. For remote access, use the SSH tunnel in the Linux instructions. Existing LAN deployments need an explicit `HOST` or `BIND_ADDR`. Docker listens on the container interface, so keep the host port mapped to loopback and use a trusted container network.

The gateway's standard proxy now rejects untrusted TLS certificates by default. Install the appropriate trusted CA for corporate proxies. Docker also restricts private upstream connections by default. For the same restriction on native installs, set `ALLOW_PRIVATE_NETWORKING=false`. Check any local model connections after upgrading.

The default port is `20130`. Set `PORT` to change it and update the client URL accordingly. SQLite stores the database at `DATA_DIR/db/data.sqlite`.

| Platform | Default data directory |
| --- | --- |
| Windows | `%APPDATA%\niner` |
| macOS, Linux, Termux | `~/.niner` |
| Docker examples above | `/data` inside the container |

Set `DATA_DIR` to move the storage directory or `DB_PATH` to choose a SQLite file. Stop Niner before copying the SQLite directory for a backup. See [the environment reference](./.env.example) for more options.

### Advanced deployment (optional)

If you prefer a separate database server, see the [PostgreSQL deployment, migration and upgrade guide](./deploy/README.md).

## Build from source

Install Git, Go 1.27 with the toolchain specified in [go.mod](./go.mod), and Bun 1.x. Build the dashboard first so Go can embed it.

```sh
git clone https://github.com/ilystack/niner.git
cd niner
cd web
bun install --frozen-lockfile
bun run build
cd ..
go build -o niner ./cmd/niner
HOST=127.0.0.1 ./niner
```

On Windows, replace the last two lines with the following PowerShell commands.

```powershell
go build -o niner.exe ./cmd/niner
$env:HOST = '127.0.0.1'
.\niner.exe
```

## Credits and license

Niner is a fork.

Released under the [MIT License](./LICENSE).
