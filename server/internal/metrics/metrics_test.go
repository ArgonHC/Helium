package metrics

import (
	"strings"
	"testing"
	"time"
)

func TestExposition(t *testing.T) {
	h := NewHTTP()
	h.Observe(200, 3*time.Millisecond)
	h.Observe(204, 80*time.Millisecond)
	h.Observe(503, 20*time.Second)
	var b strings.Builder
	w := NewWriter(&b)
	w.Family("helium_build_info", "gauge", "Build information.\nSecond line")
	w.Sample("helium_build_info", 1, "version", `0.2.0 "rc"`, "commit", `a\b`)
	h.Write(w)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"# HELP helium_build_info Build information.\\nSecond line\n# TYPE helium_build_info gauge\n",
		`helium_build_info{version="0.2.0 \"rc\"",commit="a\\b"} 1` + "\n",
		`helium_http_requests_total{code="2xx"} 2` + "\n",
		`helium_http_requests_total{code="5xx"} 1` + "\n",
		`helium_http_request_duration_seconds_bucket{le="0.005"} 1` + "\n",
		`helium_http_request_duration_seconds_bucket{le="0.05"} 1` + "\n",
		`helium_http_request_duration_seconds_bucket{le="0.1"} 2` + "\n",
		`helium_http_request_duration_seconds_bucket{le="10"} 2` + "\n",
		`helium_http_request_duration_seconds_bucket{le="+Inf"} 3` + "\n",
		"helium_http_request_duration_seconds_sum 20.083\n",
		"helium_http_request_duration_seconds_count 3\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}
