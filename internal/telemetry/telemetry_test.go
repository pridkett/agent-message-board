package telemetry

import (
	"context"
	"log/slog"
	"testing"

	"go.opentelemetry.io/otel"
)

func clearOTLPEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{EnvOTLPEndpoint, EnvOTLPTracesEndpoint, EnvOTLPMetricsEndpoint, EnvOTLPLogsEndpoint, EnvSDKDisabled, EnvLogLevel} {
		t.Setenv(k, "")
	}
}

func TestConfigFromEnvDisabledByDefault(t *testing.T) {
	clearOTLPEnv(t)
	cfg, err := ConfigFromEnv()
	if err != nil {
		t.Fatalf("ConfigFromEnv: %v", err)
	}
	if cfg.Enabled {
		t.Fatal("telemetry enabled with no OTLP endpoint configured (ADR 0014 I-1)")
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Fatalf("default log level = %v, want info", cfg.LogLevel)
	}
	if cfg.ServiceName != DefaultServiceName {
		t.Fatalf("service name = %q, want %q", cfg.ServiceName, DefaultServiceName)
	}
}

func TestConfigFromEnvEnabledByEndpoint(t *testing.T) {
	clearOTLPEnv(t)
	for _, k := range []string{EnvOTLPEndpoint, EnvOTLPTracesEndpoint, EnvOTLPMetricsEndpoint, EnvOTLPLogsEndpoint} {
		t.Run(k, func(t *testing.T) {
			clearOTLPEnv(t)
			t.Setenv(k, "http://localhost:4317")
			cfg, err := ConfigFromEnv()
			if err != nil {
				t.Fatalf("ConfigFromEnv: %v", err)
			}
			if !cfg.Enabled {
				t.Fatalf("telemetry not enabled with %s set", k)
			}
		})
	}
}

func TestConfigFromEnvSDKDisabledWins(t *testing.T) {
	clearOTLPEnv(t)
	t.Setenv(EnvOTLPEndpoint, "http://localhost:4317")
	t.Setenv(EnvSDKDisabled, "true")
	cfg, err := ConfigFromEnv()
	if err != nil {
		t.Fatalf("ConfigFromEnv: %v", err)
	}
	if cfg.Enabled {
		t.Fatal("OTEL_SDK_DISABLED=true did not disable telemetry")
	}
}

func TestConfigFromEnvLogLevel(t *testing.T) {
	clearOTLPEnv(t)
	for in, want := range map[string]slog.Level{
		"debug": slog.LevelDebug,
		"info":  slog.LevelInfo,
		"WARN":  slog.LevelWarn,
		"error": slog.LevelError,
	} {
		t.Setenv(EnvLogLevel, in)
		cfg, err := ConfigFromEnv()
		if err != nil {
			t.Fatalf("ConfigFromEnv(%s=%q): %v", EnvLogLevel, in, err)
		}
		if cfg.LogLevel != want {
			t.Fatalf("log level for %q = %v, want %v", in, cfg.LogLevel, want)
		}
	}
	t.Setenv(EnvLogLevel, "loud")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("invalid LOG_LEVEL accepted")
	}
}

func TestSetupDisabledIsNoop(t *testing.T) {
	clearOTLPEnv(t)
	cfg, err := ConfigFromEnv()
	if err != nil {
		t.Fatalf("ConfigFromEnv: %v", err)
	}
	shutdown, err := Setup(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if shutdown == nil {
		t.Fatal("shutdown is nil")
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if fields := otel.GetTextMapPropagator().Fields(); len(fields) == 0 {
		t.Fatal("propagator not installed in disabled mode")
	}
}
