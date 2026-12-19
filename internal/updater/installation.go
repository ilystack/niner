package updater

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Installation describes how the local gateway is deployed. Never take commands
// or installation policy from a remote version manifest.
type Installation struct {
	Method        string `json:"method"`
	Label         string `json:"label"`
	CanSelfUpdate bool   `json:"canSelfUpdate"`
	Command       string `json:"command,omitempty"`
	Instructions  string `json:"instructions,omitempty"`
}

// The process and filesystem identify containers, but only the deployment
// knows whether Compose builds an image or pulls one from a registry.
var detectedMethod = detectMethod()

func detectMethod() string {
	if runtime.GOOS == "linux" {
		if os.Getenv("container") != "" || os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
			return "container"
		}
		for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
			if _, err := os.Stat(marker); err == nil {
				return "container"
			}
		}
	}
	exe, _ := os.Executable()
	if isGoRun(exe) {
		return "source"
	}
	return "binary"
}

func isGoRun(exe string) bool {
	// A fresh go run builds under go-build<id>/b001/exe/.
	dir := filepath.Dir(exe)
	if filepath.Base(dir) == "exe" {
		return strings.HasPrefix(filepath.Base(filepath.Dir(filepath.Dir(dir))), "go-build")
	}
	// Go can also run a cached executable from GOCACHE/ab/ab<62 hex digits>-d/.
	hash, cached := strings.CutSuffix(filepath.Base(dir), "-d")
	if !cached || len(hash) != 64 || filepath.Base(filepath.Dir(dir)) != hash[:2] {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

// CurrentInstallation uses explicit deployment hints even on runtimes without
// marker files. A hint can never enable binary replacement in a container.
func CurrentInstallation() Installation {
	return installationForVersion(CurrentVersion)
}

func installationForVersion(targetVersion string) Installation {
	method := strings.ToLower(strings.TrimSpace(os.Getenv("NINER_INSTALL_METHOD")))
	switch method {
	case "docker-compose-build", "docker-compose", "docker-run", "docker-build", "container":
	case "docker":
		method = "container"
	case "source":
		if detectedMethod == "container" {
			method = detectedMethod
		}
	default:
		method = detectedMethod
	}

	install := Installation{Method: method}
	switch method {
	case "docker-compose-build":
		install.Label = "Docker Compose · source"
		install.Instructions = "On the Docker host, use the original Niner checkout and Compose project. Keep the data volume and .env file. Set INITIAL_PASSWORD and make sure GO_VERSION matches the toolchain in go.mod."
		install.Command = "git pull --ff-only && docker compose up -d --build"
	case "docker-compose":
		install.Label = "Docker Compose · registry"
		install.Instructions = "On the Docker host, open the directory containing your Compose file. If the image is pinned, change its tag first. Pull the image and recreate the service with its existing volumes."
		install.Command = "docker compose pull && docker compose up -d"
		// The PostgreSQL stack ships a separate database service. Leave it running.
		if os.Getenv("NINER_COMPOSE_SERVICE") == "router" {
			install.Command = "docker compose pull router && docker compose up -d --no-deps router"
		}
	case "docker-run":
		install.Label = "Docker Run"
		install.Instructions = "Pull the image on the Docker host. Then recreate the container with your original docker run options, including the same data volume, environment and ports. Pulling alone leaves the old container running."
		install.Command = "docker pull ghcr.io/ilystack/niner:latest"
		if parseSemver(targetVersion).hasPrerelease() {
			install.Command = "docker pull ghcr.io/ilystack/niner:exp"
		}
	case "docker-build":
		install.Label = "Docker · local image"
		install.Instructions = "In the Niner repository on the Docker host, rebuild the local image. Then recreate the container with your original docker run options and data volume."
		install.Command = `git pull --ff-only && docker build --build-arg GO_VERSION="$(bash scripts/go-version.sh)" -t niner:local .`
	case "container":
		install.Label = "Container"
		install.Instructions = "Use your deployment tool to pull or rebuild the image and recreate the container with the same volumes. The gateway cannot identify the host's deployment command."
	case "source":
		install.Label = "Source checkout"
		install.Instructions = "In the Niner repository, pull the changes. In the web directory, run bun install --frozen-lockfile and bun run build. Then restart the Go process from the repository root."
		install.Command = "git pull --ff-only"
	case "binary":
		install.Label = "Native binary"
		install.Command = "niner update"
		install.CanSelfUpdate = true
	}
	return install
}

// CheckSelfUpdate returns host-side instructions before a managed installation
// can download an executable, change a setting or schedule a restart.
func CheckSelfUpdate() error {
	install := CurrentInstallation()
	if install.CanSelfUpdate {
		return nil
	}
	msg := "Binary updates are disabled for " + install.Label + ". " + install.Instructions
	if install.Command != "" {
		msg += "\n" + install.Command
	}
	return errors.New(msg)
}
