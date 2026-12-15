package backend

import (
	"runtime"
	"time"
)

var metricsStartTime = time.Now()

// writeRuntimeMetrics emits process/Go-runtime series (uptime,
// goroutines, heap, GC). Scrape-time only; no external probes.
func writeRuntimeMetrics(e *exposition) {
	e.series("process_start_time_seconds", "Start time of the HarborMaster process (Unix epoch seconds).", "gauge", nil,
		float64(metricsStartTime.UnixMilli())/1000)
	e.series("harbormaster_uptime_seconds", "Seconds since the HarborMaster process started.", "gauge", nil,
		time.Since(metricsStartTime).Seconds())

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	e.series("go_goroutines", "Number of goroutines in the HarborMaster process.", "gauge", nil, float64(runtime.NumGoroutine()))
	e.series("go_memstats_alloc_bytes", "Bytes of Go heap currently allocated.", "gauge", nil, float64(ms.Alloc))
	e.series("go_memstats_sys_bytes", "Bytes of memory obtained from the OS by the Go runtime.", "gauge", nil, float64(ms.Sys))
	e.series("go_memstats_heap_idle_bytes", "Bytes in idle spans of the Go heap.", "gauge", nil, float64(ms.HeapIdle))
	e.series("go_memstats_heap_inuse_bytes", "Bytes in in-use spans of the Go heap.", "gauge", nil, float64(ms.HeapInuse))
	e.series("go_gc_cycles_total", "Completed GC cycles.", "counter", nil, float64(ms.NumGC))
	e.series("go_gc_pause_total_seconds", "Cumulative GC pause time in seconds.", "counter", nil, float64(ms.PauseTotalNs)/1e9)
}
