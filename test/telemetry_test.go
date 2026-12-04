package test

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"github.com/giantswarm/mcp-toolkit/telemetry/metrics"
	"github.com/giantswarm/mcp-toolkit/telemetry/tracing"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	collectortrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"
)

// TestTelemetryLoadsTheRenderedChart renders the example chart's
// observability env, sets it as the kubelet would, and starts mcp-toolkit's
// tracing and metrics with it: a span reaches an OTLP receiver with the
// chart's headers and the pod's resource attributes, and the Prometheus
// exporter serves /metrics on the chart's port.
func TestTelemetryLoadsTheRenderedChart(t *testing.T) {
	helm := os.Getenv("HELM")
	if helm == "" {
		helm = "helm"
	}
	run(t, helm, "dependency", "update", chart, "--skip-refresh")

	exports := make(chan *http.Request, 1)
	bodies := make(chan []byte, 1)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != "/v1/traces" {
			http.Error(w, "unexpected export", http.StatusBadRequest)
			return
		}
		select {
		case exports <- r:
			bodies <- body
		default:
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
		_, _ = w.Write(nil)
	}))
	t.Cleanup(receiver.Close)

	port := freePort(t)
	pod := render(t, helm, "resource-server.yaml",
		"--set", "oauth.enabled=false",
		"--set", "observability.otel.endpoint="+receiver.URL,
		"--set", "observability.otel.protocol=http/protobuf",
		"--set", "observability.otel.headers=X-Scope-OrgID=giantswarm",
		"--set", "observability.otel.resourceAttributes=deployment.environment.name=test",
		"--set-string", "observability.otel.samplerArg=1",
		"--set", "observability.metrics.port="+strconv.Itoa(port),
	)
	setEnv(t, pod, objects{})

	shutdownTracing, err := tracing.Init(t.Context(), tracing.WithServiceName("mcp-server"))
	require.NoError(t, err)
	_, span := otel.Tracer("test").Start(t.Context(), "call")
	span.End()
	require.NoError(t, shutdownTracing(t.Context()))

	export := <-exports
	require.Equal(t, "giantswarm", export.Header.Get("X-Scope-OrgID"))
	var request collectortrace.ExportTraceServiceRequest
	require.NoError(t, proto.Unmarshal(<-bodies, &request))
	require.Len(t, request.GetResourceSpans(), 1)
	attributes := map[string]string{}
	for _, attribute := range request.GetResourceSpans()[0].GetResource().GetAttributes() {
		attributes[attribute.GetKey()] = attribute.GetValue().GetStringValue()
	}
	require.Equal(t, "ns", attributes["k8s.namespace.name"])
	require.Equal(t, "r-mcp-server-0", attributes["k8s.pod.name"])
	require.Equal(t, "node-1", attributes["k8s.node.name"])
	require.Equal(t, "test", attributes["deployment.environment.name"])

	shutdownMetrics, err := metrics.Init(t.Context(), metrics.WithServiceName("mcp-server"))
	require.NoError(t, err)
	scrape, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+"/metrics", nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(scrape)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.NoError(t, shutdownMetrics(t.Context()))
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())
	return port
}
