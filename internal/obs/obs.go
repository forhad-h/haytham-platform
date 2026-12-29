// Package obs sets up the orchestrator's own observability (Plan 14): OpenTelemetry metrics and traces
// for provisioning latency, active runs and request errors. This is the platform's health, separate
// from the range telemetry of Plan 18.
//
// Metrics are always exported on a Prometheus /metrics endpoint. Traces (and OTLP metrics) are exported
// only when an OTLP endpoint is configured — point it at al-Idrisi's OpenTelemetry Collector rather than
// standing up a second stack.
package obs

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Config configures observability. OTLPEndpoint empty leaves tracing off (metrics still serve on
// /metrics).
type Config struct {
	ServiceName    string
	ServiceVersion string
	// OTLPEndpoint is a host:port for an OTLP/gRPC collector (for example al-Idrisi's). Empty disables
	// the trace exporter.
	OTLPEndpoint string
	// OTLPInsecure sends over plaintext gRPC (dev clusters without TLS).
	OTLPInsecure bool
}

// Provider holds the configured telemetry and a shutdown hook.
type Provider struct {
	meter          metric.Meter
	mp             *sdkmetric.MeterProvider
	tp             *sdktrace.TracerProvider
	metricsHandler http.Handler
	registered     []metric.Registration
}

// Setup configures global OpenTelemetry metrics and (optionally) traces. Call Shutdown on exit.
func Setup(ctx context.Context, cfg Config) (*Provider, error) {
	res, err := resource.New(ctx, resource.WithAttributes(
		attribute.String("service.name", cfg.ServiceName),
		attribute.String("service.version", cfg.ServiceVersion),
	))
	if err != nil {
		return nil, err
	}

	promExp, err := otelprom.New()
	if err != nil {
		return nil, err
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithResource(res), sdkmetric.WithReader(promExp))
	otel.SetMeterProvider(mp)

	p := &Provider{
		meter:          mp.Meter(cfg.ServiceName),
		mp:             mp,
		metricsHandler: promhttp.Handler(),
	}

	if cfg.OTLPEndpoint != "" {
		opts := []otlptracegrpc.Option{otlptracegrpc.WithEndpoint(cfg.OTLPEndpoint)}
		if cfg.OTLPInsecure {
			opts = append(opts, otlptracegrpc.WithInsecure())
		}
		exp, err := otlptracegrpc.New(ctx, opts...)
		if err != nil {
			_ = mp.Shutdown(ctx)
			return nil, err
		}
		tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res))
		otel.SetTracerProvider(tp)
		p.tp = tp
	}
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	return p, nil
}

// MetricsHandler serves Prometheus metrics (wire it at GET /metrics).
func (p *Provider) MetricsHandler() http.Handler { return p.metricsHandler }

// Meter returns the orchestrator's meter for custom instruments.
func (p *Provider) Meter() metric.Meter { return p.meter }

// ObserveActiveRuns registers an observable gauge reporting how many runs are currently active.
func (p *Provider) ObserveActiveRuns(count func(context.Context) int64) error {
	g, err := p.meter.Int64ObservableGauge("haytham.runs.active",
		metric.WithDescription("Runs currently provisioning or running."))
	if err != nil {
		return err
	}
	reg, err := p.meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		o.ObserveInt64(g, count(ctx))
		return nil
	}, g)
	if err != nil {
		return err
	}
	p.registered = append(p.registered, reg)
	return nil
}

// provisionHist returns the range-provisioning-duration histogram.
func (p *Provider) provisionHist() (metric.Float64Histogram, error) {
	return p.meter.Float64Histogram("haytham.provision.duration",
		metric.WithDescription("Range provisioning duration."), metric.WithUnit("s"))
}

// RecordProvision records one range-provisioning duration in seconds, tagged with the outcome. Use it when
// the caller already measured the elapsed time (for example the Temporal workflow, which brackets
// provisioning with its own deterministic clock). An instrument error is swallowed: metrics are
// best-effort and never fail a run.
func (p *Provider) RecordProvision(seconds float64, ok bool) {
	h, err := p.provisionHist()
	if err != nil {
		return
	}
	outcome := "ok"
	if !ok {
		outcome = "error"
	}
	h.Record(context.Background(), seconds, metric.WithAttributes(attribute.String("outcome", outcome)))
}

// ProvisionTimer records range provisioning durations. The returned function, called when provisioning
// finishes, records the elapsed time tagged with the outcome. Use it on the in-process path, which times
// provisioning with a wall clock; the Temporal path uses RecordProvision with its own measured elapsed.
func (p *Provider) ProvisionTimer() (func(ok bool), error) {
	if _, err := p.provisionHist(); err != nil {
		return nil, err
	}
	start := time.Now()
	return func(ok bool) {
		p.RecordProvision(time.Since(start).Seconds(), ok)
	}, nil
}

// Shutdown flushes and stops the providers.
func (p *Provider) Shutdown(ctx context.Context) error {
	var errs []error
	for _, r := range p.registered {
		errs = append(errs, r.Unregister())
	}
	if p.tp != nil {
		errs = append(errs, p.tp.Shutdown(ctx))
	}
	errs = append(errs, p.mp.Shutdown(ctx))
	return errors.Join(errs...)
}
