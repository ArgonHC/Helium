// Package metrics writes the Prometheus text exposition format (version
// 0.0.4) and keeps the HTTP request counters. Every other figure is read
// from its owner (hub, SFU, database pool) when the endpoint is scraped.
package metrics

import (
	"bufio"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ContentType is the media type of the exposition format.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// Buckets are the upper bounds, in seconds, of the request duration
// histogram.
var Buckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// HTTP counts requests by status class and records their durations.
type HTTP struct {
	mu      sync.Mutex
	classes [5]uint64 // 1xx ... 5xx
	buckets []uint64  // per bucket, not cumulative; the last one is +Inf
	count   uint64
	sum     float64
}

// NewHTTP returns empty request counters.
func NewHTTP() *HTTP {
	return &HTTP{buckets: make([]uint64, len(Buckets)+1)}
}

// Observe records one finished request.
func (h *HTTP) Observe(status int, d time.Duration) {
	class := status/100 - 1
	if class < 0 || class > 4 {
		class = 4
	}
	sec := d.Seconds()
	i := 0
	for i < len(Buckets) && sec > Buckets[i] {
		i++
	}
	h.mu.Lock()
	h.classes[class]++
	h.buckets[i]++
	h.count++
	h.sum += sec
	h.mu.Unlock()
}

// Write adds the request counter and the duration histogram.
func (h *HTTP) Write(w *Writer) {
	h.mu.Lock()
	classes := h.classes
	buckets := append([]uint64(nil), h.buckets...)
	count, sum := h.count, h.sum
	h.mu.Unlock()

	w.Family("helium_http_requests_total", "counter", "HTTP requests handled, by status class.")
	for i, n := range classes {
		w.Sample("helium_http_requests_total", float64(n), "code", strconv.Itoa(i+1)+"xx")
	}
	const name = "helium_http_request_duration_seconds"
	w.Family(name, "histogram", "HTTP request duration (WebSocket sessions excluded).")
	var cum uint64
	for i, le := range Buckets {
		cum += buckets[i]
		w.Sample(name+"_bucket", float64(cum), "le", formatFloat(le))
	}
	w.Sample(name+"_bucket", float64(count), "le", "+Inf")
	w.Sample(name+"_sum", sum)
	w.Sample(name+"_count", float64(count))
}

// Writer writes metric families. The first write error is kept and
// returned by Flush.
type Writer struct {
	b *bufio.Writer
}

// NewWriter writes to out.
func NewWriter(out io.Writer) *Writer {
	return &Writer{b: bufio.NewWriter(out)}
}

// Family writes the HELP and TYPE lines of a metric.
func (w *Writer) Family(name, typ, help string) {
	_, _ = w.b.WriteString("# HELP " + name + " " + escapeHelp(help) + "\n# TYPE " + name + " " + typ + "\n")
}

// Sample writes one sample; labels are name/value pairs.
func (w *Writer) Sample(name string, v float64, labels ...string) {
	_, _ = w.b.WriteString(name)
	if len(labels) >= 2 {
		_ = w.b.WriteByte('{')
		for i := 0; i+1 < len(labels); i += 2 {
			if i > 0 {
				_ = w.b.WriteByte(',')
			}
			_, _ = w.b.WriteString(labels[i] + `="` + escapeLabel(labels[i+1]) + `"`)
		}
		_ = w.b.WriteByte('}')
	}
	_, _ = w.b.WriteString(" " + formatFloat(v) + "\n")
}

// Gauge writes a gauge with a single sample.
func (w *Writer) Gauge(name, help string, v float64) {
	w.Family(name, "gauge", help)
	w.Sample(name, v)
}

// Counter writes a counter with a single sample.
func (w *Writer) Counter(name, help string, v float64) {
	w.Family(name, "counter", help)
	w.Sample(name, v)
}

// Flush writes buffered output.
func (w *Writer) Flush() error { return w.b.Flush() }

// Bool returns 1 for true.
func Bool(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// Timestamp returns Unix seconds, or 0 for nil.
func Timestamp(t *time.Time) float64 {
	if t == nil || t.IsZero() {
		return 0
	}
	return float64(t.UnixMilli()) / 1000
}

func formatFloat(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	case math.IsNaN(v):
		return "NaN"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

var (
	helpEscaper  = strings.NewReplacer(`\`, `\\`, "\n", `\n`)
	labelEscaper = strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`)
)

func escapeHelp(s string) string  { return helpEscaper.Replace(s) }
func escapeLabel(s string) string { return labelEscaper.Replace(s) }
