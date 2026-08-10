// Package telemetry configures OpenTelemetry logs, traces, and metrics per
// ADR 0014. Export is a no-op unless a standard OTEL_* OTLP endpoint variable
// is set; the stdout JSON log sink always operates.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"go.opentelemetry.io/contrib/exporters/autoexport"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.34.0"
)

// Environment variables read by ConfigFromEnv. The OTEL_* names are the
// standard OpenTelemetry SDK variables (ADR 0014 D3); additional OTEL_*
// variables (protocol, headers, intervals, ...) are honored by the SDK and
// autoexport directly.
const (
	// EnvLogLevel sets the stdout log sink level: debug|info|warn|error.
	EnvLogLevel = "LOG_LEVEL"
	// EnvOTLPEndpoint enables telemetry export when set (as do the
	// signal-specific variants below).
	EnvOTLPEndpoint        = "OTEL_EXPORTER_OTLP_ENDPOINT"
	EnvOTLPTracesEndpoint  = "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"
	EnvOTLPMetricsEndpoint = "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"
	EnvOTLPLogsEndpoint    = "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"
	// EnvSDKDisabled forces telemetry off even with an endpoint configured.
	EnvSDKDisabled = "OTEL_SDK_DISABLED"
	// EnvServiceName overrides the default service.name resource attribute.
	EnvServiceName = "OTEL_SERVICE_NAME"
)

// DefaultServiceName is used when OTEL_SERVICE_NAME is unset.
const DefaultServiceName = "coord-api"

// Config controls telemetry setup and the stdout log sink.
type Config struct {
	// ServiceName is the service.name resource attribute default; the
	// OTEL_SERVICE_NAME / OTEL_RESOURCE_ATTRIBUTES variables win over it.
	ServiceName string
	// LogLevel is the stdout JSON sink level.
	LogLevel slog.Level
	// Enabled reports whether OTLP export is active (ADR 0014 D2).
	Enabled bool
}

// ConfigFromEnv resolves Config per ADR 0014: telemetry is enabled iff an
// OTLP endpoint variable is set and OTEL_SDK_DISABLED is not "true".
func ConfigFromEnv() (Config, error) {
	cfg := Config{
		ServiceName: DefaultServiceName,
		LogLevel:    slog.LevelInfo,
		Enabled:     otlpConfigured() && os.Getenv(EnvSDKDisabled) != "true",
	}
	if lvl := os.Getenv(EnvLogLevel); lvl != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(lvl)); err != nil {
			return Config{}, fmt.Errorf("invalid %s %q: %w", EnvLogLevel, lvl, err)
		}
	}
	return cfg, nil
}

func otlpConfigured() bool {
	for _, k := range []string{EnvOTLPEndpoint, EnvOTLPTracesEndpoint, EnvOTLPMetricsEndpoint, EnvOTLPLogsEndpoint} {
		if os.Getenv(k) != "" {
			return true
		}
	}
	return false
}

// Setup installs the global propagator and, when cfg.Enabled, the global
// trace/metric/log providers exporting per the standard OTEL_* environment.
// The returned shutdown flushes and stops the providers; it is safe to call
// in all cases.
func Setup(ctx context.Context, cfg Config) (shutdown func(context.Context) error, err error) {
	// Propagation costs nothing without a recording span and lets an
	// upstream traceparent flow through even when export is off.
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{},
	))

	if !cfg.Enabled {
		return func(context.Context) error { return nil }, nil
	}

	res := resource.Default()
	if os.Getenv(EnvServiceName) == "" {
		// Overlay our fallback service.name; a schemaless overlay avoids
		// schema-URL conflicts with whatever semconv version the SDK's
		// default resource carries.
		merged, err := resource.Merge(res, resource.NewSchemaless(semconv.ServiceName(cfg.ServiceName)))
		if err != nil {
			return nil, fmt.Errorf("telemetry resource: %w", err)
		}
		res = merged
	}

	var shutdowns []func(context.Context) error
	shutdown = func(ctx context.Context) error {
		var errs []error
		for _, fn := range shutdowns {
			errs = append(errs, fn(ctx))
		}
		return errors.Join(errs...)
	}
	fail := func(e error) (func(context.Context) error, error) {
		_ = shutdown(ctx)
		return nil, e
	}

	spanExporter, err := autoexport.NewSpanExporter(ctx)
	if err != nil {
		return fail(fmt.Errorf("span exporter: %w", err))
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(spanExporter),
		sdktrace.WithResource(res),
	)
	shutdowns = append(shutdowns, tp.Shutdown)
	otel.SetTracerProvider(tp)

	metricReader, err := autoexport.NewMetricReader(ctx)
	if err != nil {
		return fail(fmt.Errorf("metric reader: %w", err))
	}
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(metricReader),
		sdkmetric.WithResource(res),
	)
	shutdowns = append(shutdowns, mp.Shutdown)
	otel.SetMeterProvider(mp)

	logExporter, err := autoexport.NewLogExporter(ctx)
	if err != nil {
		return fail(fmt.Errorf("log exporter: %w", err))
	}
	lp := sdklog.NewLoggerProvider(
		sdklog.WithProcessor(sdklog.NewBatchProcessor(logExporter)),
		sdklog.WithResource(res),
	)
	shutdowns = append(shutdowns, lp.Shutdown)
	global.SetLoggerProvider(lp)

	return shutdown, nil
}
