package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type incompleteContentWriter struct{ err error }

func (w incompleteContentWriter) Write(p []byte) (int, error) { return len(p) / 2, w.err }

func TestArtifactContentRejectsIncompleteOutput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "complete artifact body")
	}))
	defer server.Close()
	for _, outputErr := range []error{io.ErrClosedPipe, nil} {
		name := "short write without error"
		if outputErr != nil {
			name = "write error"
		}
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			code, err := runWithEnv([]string{"artifact", "get", "0198f400-8e6f-7071-8283-4e5f60718293", "--content"}, incompleteContentWriter{outputErr}, &stderr,
				[]string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
			if code != 1 || err == nil {
				t.Fatalf("incomplete output reported success: writerErr=%v code=%d err=%v", outputErr, code, err)
			}
		})
	}
}

func TestArtifactContentIntegrity(t *testing.T) {
	for _, content := range []string{"π🙂 no newline", "two trailing lines\n\n", "mixed\r\nline endings\n"} {
		t.Run(content, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, content)
			}))
			defer server.Close()
			var stdout, stderr bytes.Buffer
			code, err := runWithEnv([]string{"artifact", "get", "0198f400-8e6f-7071-8283-4e5f60718293", "--content"}, &stdout, &stderr,
				[]string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
			if code != 0 || err != nil || stdout.String() != content {
				t.Fatalf("content changed: code=%d err=%v got=%q want=%q", code, err, stdout.String(), content)
			}
		})
	}
}

func TestArtifactContentRejectsTruncatedInput(t *testing.T) {
	server := truncatingServer(t, strings.Repeat("content", 1000), 40)
	defer server.Close()
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"--retries", "0", "artifact", "get", "0198f400-8e6f-7071-8283-4e5f60718293", "--content"}, &stdout, &stderr,
		[]string{"COORD_SERVER_URL=" + server.URL, "COORD_TOKEN=coord_test", "COORD_NO_PROJECT=1", "HOME=" + t.TempDir()}, server.Client())
	if code == 0 || stdout.Len() != 0 {
		t.Fatalf("truncated input reported success: code=%d err=%v stdout=%q", code, err, stdout.String())
	}
}
