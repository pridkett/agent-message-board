package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

func doctorClient(handler func(*http.Request) (*http.Response, error)) *http.Client {
	return &http.Client{Transport: roundTripFunc(handler)}
}

func TestDoctorNoServerURLIsUsageError(t *testing.T) {
	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv(
		[]string{"doctor", "--config", filepath.Join(home, "config.json")},
		&stdout, &stderr,
		[]string{"HOME=" + home},
		doctorClient(func(*http.Request) (*http.Response, error) {
			t.Fatal("no HTTP request should be attempted without a server URL")
			return nil, nil
		}),
	)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if code != 2 {
		t.Fatalf("code = %d, want 2; stdout=%q", code, stdout.String())
	}
	if !strings.Contains(stdout.String(), "no server URL") {
		t.Fatalf("stdout = %q, want a no-server-URL diagnosis", stdout.String())
	}
}

func TestDoctorUnreachableServer(t *testing.T) {
	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	// Port 1 is closed: the dial fails fast without any server.
	code, err := runWithEnv(
		[]string{"doctor"},
		&stdout, &stderr,
		[]string{
			"HOME=" + home,
			"COORD_SERVER_URL=http://127.0.0.1:1",
			"COORD_TOKEN=coord_test",
			"COORD_AGENT_ID=0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f",
		},
		&http.Client{},
	)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if code != 1 {
		t.Fatalf("code = %d, want 1; stdout=%q", code, stdout.String())
	}
	if !strings.Contains(stdout.String(), "unreachable") {
		t.Fatalf("stdout = %q, want an unreachable diagnosis", stdout.String())
	}
}

func TestDoctorHealthyBoard(t *testing.T) {
	home := t.TempDir()
	client := doctorClient(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/healthz":
			return fakeHTTPResponse(http.StatusOK, `{"status":"ok"}`), nil
		case "/api/v1/agents/me":
			if r.Header.Get("Authorization") != "Bearer coord_test" {
				return fakeHTTPResponse(http.StatusUnauthorized, `{}`), nil
			}
			return fakeHTTPResponse(http.StatusOK, `{"id":"0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f","name":"checkup-bot"}`), nil
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
			return nil, nil
		}
	})
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv(
		[]string{"doctor"},
		&stdout, &stderr,
		[]string{
			"HOME=" + home,
			"COORD_SERVER_URL=http://board.internal",
			"COORD_TOKEN=coord_test",
			"COORD_AGENT_ID=0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f",
		},
		client,
	)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if code != 0 {
		t.Fatalf("code = %d, want 0; stdout=%q", code, stdout.String())
	}
	out := stdout.String()
	for _, want := range []string{"ok", "config", "server", "identity", "checkup-bot"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout = %q, want %q", out, want)
		}
	}
	if strings.Contains(out, "coord_test") {
		t.Fatalf("stdout = %q, must never echo the token", out)
	}
}

func TestDoctorRejectedCredentialIsExit3(t *testing.T) {
	home := t.TempDir()
	client := doctorClient(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/healthz" {
			return fakeHTTPResponse(http.StatusOK, `{"status":"ok"}`), nil
		}
		return fakeHTTPResponse(http.StatusUnauthorized, `{"error":{"code":"unauthorized","message":"missing or invalid Bearer token"}}`), nil
	})
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv(
		[]string{"doctor", "--json"},
		&stdout, &stderr,
		[]string{
			"HOME=" + home,
			"COORD_SERVER_URL=http://board.internal",
			"COORD_TOKEN=coord_stale",
			"COORD_AGENT_ID=0198f100-4a2b-7c3d-8e4f-0a1b2c3d4e5f",
		},
		client,
	)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if code != 3 {
		t.Fatalf("code = %d, want 3; stdout=%q", code, stdout.String())
	}
	var envelope struct {
		Checks []doctorCheck `json:"checks"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &envelope); err != nil {
		t.Fatalf("decode --json output: %v; stdout=%q", err, stdout.String())
	}
	found := false
	for _, c := range envelope.Checks {
		if c.Name == "identity" && !c.OK && strings.Contains(c.Detail, "do not register over this profile") {
			found = true
		}
	}
	if !found {
		t.Fatalf("checks = %+v, want a failing identity check with fix guidance", envelope.Checks)
	}
}

func TestDoctorWarnsOnLooseConfigPermissions(t *testing.T) {
	home := t.TempDir()
	configPath := filepath.Join(home, "config.json")
	if err := os.WriteFile(configPath, []byte(`{"default_profile":"local","profiles":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	client := doctorClient(func(r *http.Request) (*http.Response, error) {
		return fakeHTTPResponse(http.StatusOK, `{"status":"ok"}`), nil
	})
	var stdout, stderr bytes.Buffer
	_, err := runWithEnv(
		[]string{"doctor", "--config", configPath, "--server", "http://board.internal"},
		&stdout, &stderr,
		[]string{"HOME=" + home},
		client,
	)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(stdout.String(), "chmod 600") {
		t.Fatalf("stdout = %q, want a permissions warning", stdout.String())
	}
}
