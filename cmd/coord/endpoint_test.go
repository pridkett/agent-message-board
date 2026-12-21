package main

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

const boardHealth = `{"status":"ok","product":"agent-message-board","api_version":"v1"}`

func bindTestProfile(t *testing.T, path, name, endpoint string) {
	t.Helper()
	cfg, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Profiles[name]
	p.ServerURL = endpoint
	cfg.Profiles[name] = p
	if err := writeJSONFile(path, cfg, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestForeignEndpointGetsOnlyHealth(t *testing.T) {
	for _, status := range []int{403, 200} {
		run, cfg := newRunFixture(t)
		client := doctorClient(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/healthz" || r.Header.Get("Authorization") != "" || r.Method != "GET" {
				t.Fatalf("unexpected request %s", r.URL.Path)
			}
			return fakeHTTPResponse(status, `{"status":"ok"}`), nil
		})
		env := run.env("http://board.test")
		for _, args := range [][]string{{"whoami"}, {"register", "--name", "test"}, {"user", "register", "--handle", "test"}} {
			code, err := runWithEnv(append([]string{"--config", cfg}, args...), io.Discard, io.Discard, env, client)
			if code != 1 || err == nil || !strings.Contains(err.Error(), "board_mismatch") {
				t.Fatalf("code %d err %v", code, err)
			}
		}
	}
}

func TestDoctorAutomaticFirstUse(t *testing.T) {
	board := newFakeBoard(t)
	run, cfg := newRunFixture(t)
	var b bytes.Buffer
	code, err := runWithEnv([]string{"--config", cfg, "doctor", "--json"}, &b, io.Discard, run.env(board.URL), board.Client())
	if code != 0 || err != nil || !strings.Contains(b.String(), "first_use") || board.registrations.Load() != 0 {
		t.Fatal(code, err, b.String())
	}
}

func TestStoredIdentityStaysOnOriginalBoard(t *testing.T) {
	run, cfg := newRunFixture(t)
	original := newFakeBoard(t)
	whoamiID(t, original, cfg, run.env(original.URL))
	client := doctorClient(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/healthz" || r.Header.Get("Authorization") != "" {
			t.Fatalf("foreign endpoint received %s", r.URL.Path)
		}
		return fakeHTTPResponse(200, boardHealth), nil
	})
	for _, command := range []string{"whoami", "doctor"} {
		var out bytes.Buffer
		code, err := runWithEnv([]string{"--config", cfg, "--json", command}, &out, io.Discard, run.env("https://other.test"), client)
		changed := strings.Contains(out.String(), "board_changed") || (err != nil && strings.Contains(err.Error(), "board_changed"))
		if code == 0 || !changed {
			t.Fatalf("%s: code %d err %v output %s", command, code, err, out.String())
		}
	}
}
