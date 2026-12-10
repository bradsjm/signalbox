// Contract: Setup turns trace export on only when an OTLP endpoint is set and
// neither OTEL_SDK_DISABLED=true nor OTEL_TRACES_EXPORTER=none turns it off,
// and it refuses an exporter or protocol that it cannot honor.
// Defect: a gateway without OTEL_* variables that exports spans (to the
// default localhost endpoint), a disabled SDK that still exports, or an
// unsupported value that silently drops all traces.
// No stronger test covers it: the gateway trace tests install a provider
// directly and never call Setup.
package tracing

import (
	"context"
	"testing"
)

func TestSetup_EnvironmentGating(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr bool
	}{
		{name: "no endpoint", env: map[string]string{}},
		{name: "disabled sdk", env: map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318", "OTEL_SDK_DISABLED": "TRUE"}},
		{name: "exporter none", env: map[string]string{"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT": "http://collector:4318", "OTEL_TRACES_EXPORTER": "none"}},
		{name: "exporter console", env: map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318", "OTEL_TRACES_EXPORTER": "console"}, wantErr: true},
		{name: "protocol json", env: map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318", "OTEL_EXPORTER_OTLP_PROTOCOL": "http/json"}, wantErr: true},
		{name: "protocol grpc", env: map[string]string{"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT": "http://collector:4317", "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL": "grpc"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// key holds one variable that Setup reads; each case starts without them.
			for _, key := range []string{"OTEL_SDK_DISABLED", "OTEL_TRACES_EXPORTER", "OTEL_EXPORTER_OTLP_ENDPOINT",
				"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_PROTOCOL", "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL"} {
				t.Setenv(key, tt.env[key])
			}
			_, on, err := Setup(context.Background(), "test", "install")
			if (err != nil) != tt.wantErr {
				t.Fatalf("Setup() error = %v, want error %v", err, tt.wantErr)
			}
			if on {
				t.Error("Setup() turned tracing on, want off")
			}
			if Propagates() {
				t.Error("Setup() installed a propagator, want none")
			}
		})
	}
}
