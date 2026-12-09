package scripts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildTestTarGz(t *testing.T, name string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(payload))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func setupFakeIshEnv(t *testing.T, archiveBytes []byte, failArchiveAttempts int) (binDir, installDir, homeDir string) {
	t.Helper()
	root := t.TempDir()
	binDir = filepath.Join(root, "bin")
	installDir = filepath.Join(root, "install")
	homeDir = filepath.Join(root, "home")
	fixturesDir := filepath.Join(root, "fixtures")
	for _, dir := range []string{binDir, installDir, homeDir, fixturesDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range []string{"sh", "mktemp", "sha256sum", "tar", "gzip", "mkdir", "chmod", "mv", "rm", "cat"} {
		target, err := exec.LookPath(tool)
		if err != nil {
			t.Fatalf("missing host tool %s: %v", tool, err)
		}
		if err := os.Symlink(target, filepath.Join(binDir, tool)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(binDir, "sleep"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	archiveName := "appleseum-v1.1.0-ios-ish.tar.gz"
	archivePath := filepath.Join(fixturesDir, archiveName)
	if err := os.WriteFile(archivePath, archiveBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archiveBytes)
	sumsContent := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), archiveName)
	sumsPath := filepath.Join(fixturesDir, "SHA256SUMS")
	if err := os.WriteFile(sumsPath, []byte(sumsContent), 0o644); err != nil {
		t.Fatal(err)
	}

	unameScript := `#!/bin/sh
case "${1:-}" in
  -s) printf 'Linux\n' ;;
  -m) printf 'i686\n' ;;
  -o) printf 'Linux\n' ;;
  *) printf 'Linux\n' ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "uname"), []byte(unameScript), 0o755); err != nil {
		t.Fatal(err)
	}

	countFile := filepath.Join(root, "archive-attempts")
	wgetScript := fmt.Sprintf(`#!/bin/sh
out=""
url=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -q) shift ;;
    -O) out="$2"; shift 2 ;;
    *) url="$1"; shift ;;
  esac
done
case "$url" in
  */SHA256SUMS)
    cat %q >"$out"
    exit 0
    ;;
  */%s)
    n=0
    if [ -f %q ]; then
      read -r n <%q || n=0
    fi
    n=$((n + 1))
    printf '%%s\n' "$n" >%q
    if [ "$n" -le %d ]; then
      printf 'partial-corrupt-data' >"$out"
      exit 1
    fi
    cat %q >"$out"
    exit 0
    ;;
esac
exit 1
`, sumsPath, archiveName, countFile, countFile, countFile, failArchiveAttempts, archivePath)
	if err := os.WriteFile(filepath.Join(binDir, "wget"), []byte(wgetScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return binDir, installDir, homeDir
}

func runUnixInstallerWithPath(t *testing.T, pathEnv, binDir, installDir, homeDir string) (string, string, error) {
	t.Helper()
	scriptPath := filepath.Join("..", "install", "unix.sh")
	shPath := filepath.Join(binDir, "sh")
	cmd := exec.Command(shPath, scriptPath)
	cmd.Env = []string{
		"PATH=" + pathEnv,
		"HOME=" + homeDir,
		"APPLESEUM_INSTALL_DIR=" + installDir,
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func runUnixInstaller(t *testing.T, binDir, installDir, homeDir string) (string, string, error) {
	t.Helper()
	return runUnixInstallerWithPath(t, binDir, binDir, installDir, homeDir)
}

func TestUnixInstallerRetriesWgetOnTransientFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell installer test")
	}
	payload := []byte("#!/bin/sh\necho synthetic-appleseum\n")
	archive := buildTestTarGz(t, "appleseum", payload)
	binDir, installDir, homeDir := setupFakeIshEnv(t, archive, 2)

	stdout, stderr, err := runUnixInstaller(t, binDir, installDir, homeDir)
	if err != nil {
		t.Fatalf("installer failed after retries: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	for _, want := range []string{"retrying (1/3)", "retrying (2/3)"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("missing retry message %q in stderr:\n%s", want, stderr)
		}
	}
	if !strings.Contains(stdout, "Installing appleseum-v1.1.0 (ios-ish)") || !strings.Contains(stdout, "Installed:") {
		t.Fatalf("unexpected installer stdout:\n%s", stdout)
	}
	installed, err := os.ReadFile(filepath.Join(installDir, "appleseum"))
	if err != nil || !bytes.Equal(installed, payload) {
		t.Fatalf("installed binary mismatch: err=%v len=%d", err, len(installed))
	}
}

func TestUnixInstallerPrintsIshCurlHintAfterWgetRetriesExhausted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell installer test")
	}
	archive := buildTestTarGz(t, "appleseum", []byte("unused"))
	binDir, installDir, homeDir := setupFakeIshEnv(t, archive, 10)

	stdout, stderr, err := runUnixInstaller(t, binDir, installDir, homeDir)
	if err == nil {
		t.Fatalf("expected installer failure\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
	}
	for _, want := range []string{"retrying (1/3)", "retrying (2/3)", "retrying (3/3)", "apk add curl", "Could not download appleseum-v1.1.0-ios-ish.tar.gz"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("missing %q in stderr:\n%s", want, stderr)
		}
	}
	if _, statErr := os.Stat(filepath.Join(installDir, "appleseum")); !os.IsNotExist(statErr) {
		t.Fatalf("failed download created target binary: %v", statErr)
	}
}

func TestUnixInstallerPrintsRunCommandOnUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell installer test")
	}
	payload := []byte("#!/bin/sh\necho synthetic-appleseum\n")
	archive := buildTestTarGz(t, "appleseum", payload)
	binDir, installDir, homeDir := setupFakeIshEnv(t, archive, 0)
	dest := filepath.Join(installDir, "appleseum")

	if _, stderr, err := runUnixInstaller(t, binDir, installDir, homeDir); err != nil {
		t.Fatalf("initial install failed: %v\nstderr:\n%s", err, stderr)
	}

	stdout, stderr, err := runUnixInstaller(t, binDir, installDir, homeDir)
	if err != nil {
		t.Fatalf("update off PATH failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	for _, want := range []string{
		"Updated: " + dest,
		"Add this directory to PATH in your shell configuration: " + installDir,
		"Data was not changed. If you used --data, keep the same path when starting Appleseum.",
		fmt.Sprintf("Run: %q", dest),
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("missing %q in update stdout (off PATH):\n%s", want, stdout)
		}
	}

	pathWithInstallDir := installDir + string(os.PathListSeparator) + binDir
	stdout, stderr, err = runUnixInstallerWithPath(t, pathWithInstallDir, binDir, installDir, homeDir)
	if err != nil {
		t.Fatalf("update on PATH failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	for _, want := range []string{
		"Updated: " + dest,
		"Data was not changed. If you used --data, keep the same path when starting Appleseum.",
		"Run: appleseum",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("missing %q in update stdout (on PATH):\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "Add this directory to PATH") {
		t.Fatalf("unexpected PATH hint when installDir is on PATH:\n%s", stdout)
	}
}
