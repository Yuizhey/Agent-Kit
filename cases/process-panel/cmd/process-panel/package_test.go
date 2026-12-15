package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestPackagedStartup(t *testing.T) {
	binary := os.Getenv("PROCESS_PANEL_PACKAGED_BINARY")
	if binary == "" {
		t.Skip("set PROCESS_PANEL_PACKAGED_BINARY to the extracted executable")
	}
	workDir := t.TempDir()
	dataDir := filepath.Join(workDir, "local data")
	port := availablePort(t)
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, "-port", fmt.Sprint(port), "-data-dir", dataDir)
	command.Dir = workDir
	// Exercise registration without changing the user's normal macOS or Linux startup entries.
	command.Env = append(os.Environ(), "HOME="+workDir, "XDG_CONFIG_HOME="+workDir)
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = command.Process.Kill()
		_ = command.Wait()
	}()
	scanner := bufio.NewScanner(stdout)
	address := fmt.Sprintf("127.0.0.1:%d", port)
	if !scanner.Scan() || scanner.Text() != "Process Panel is listening at http://"+address {
		t.Fatalf("packaged startup output: %q, %v", scanner.Text(), scanner.Err())
	}

	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	base := "http://" + address
	get := func(path, host string, status int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != status {
			t.Fatalf("GET %s: %s, %v", path, response.Status, err)
		}
		return body
	}
	index := get("/", address, http.StatusOK)
	if !bytes.Contains(index, []byte("<title>Process Panel</title>")) {
		t.Fatal("package did not serve the embedded UI")
	}
	asset := regexp.MustCompile(`src="(/assets/[^"]+\.js)"`).FindSubmatch(index)
	if len(asset) < 2 || len(get(string(asset[1]), address, http.StatusOK)) == 0 {
		t.Fatal("package did not serve the embedded JavaScript")
	}
	get("/", "outside.example", http.StatusForbidden)

	// A wildcard listener would prevent another socket from binding the same port on any interface.
	for _, ip := range localIPv4(t) {
		listener, err := net.Listen("tcp4", net.JoinHostPort(ip, fmt.Sprint(port)))
		if err != nil {
			t.Fatalf("packaged service occupied non-loopback address %s: %v", ip, err)
		}
		listener.Close()
	}

	const startupPath = "/api/settings/startup"
	updateStartup := func(enabled bool) error {
		payload := fmt.Sprintf(`{"enabled":%t}`, enabled)
		req, err := http.NewRequest(http.MethodPut, base+startupPath, strings.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		response, err := client.Do(req)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(response.Body)
			return fmt.Errorf("set startup to %t: %s: %s", enabled, response.Status, body)
		}
		return nil
	}
	assertStartup := func(want bool) {
		t.Helper()
		var value struct{ Enabled *bool }
		body := get(startupPath, address, http.StatusOK)
		if err := json.Unmarshal(body, &value); err != nil || value.Enabled == nil || *value.Enabled != want {
			t.Fatalf("startup state: want %t, got %s (%v)", want, body, err)
		}
	}
	assertStartup(false)
	// Windows uses a temporary data-directory key in HKCU rather than the normal installation key.
	defer func() {
		if err := updateStartup(false); err != nil {
			t.Error(err)
		}
	}()
	if err := updateStartup(true); err != nil {
		t.Fatal(err)
	}
	assertStartup(true)
	if err := updateStartup(false); err != nil {
		t.Fatal(err)
	}
	assertStartup(false)
	if _, err := os.Stat(filepath.Join(dataDir, "settings.sqlite")); err != nil {
		t.Fatalf("package did not create its local database: %v", err)
	}
	t.Logf("%s/%s package served the UI and toggled sign-in registration", runtime.GOOS, runtime.GOARCH)
}

func availablePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}

func localIPv4(t *testing.T) []string {
	t.Helper()
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	var ips []string
	for _, address := range addresses {
		if subnet, ok := address.(*net.IPNet); ok && subnet.IP.To4() != nil && !subnet.IP.IsLoopback() {
			ips = append(ips, subnet.IP.String())
		}
	}
	return ips
}
