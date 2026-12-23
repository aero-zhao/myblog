package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// 仅保存聚合数据。名称来自代码，完全不保存 SQL、参数、请求地址和个人信息。
type timings struct {
	Count, Slow, Errors int64
	Total, Max          time.Duration
}

func (t *timings) add(d, limit time.Duration) {
	t.Count++
	t.Total += d
	t.Max = max(d, t.Max)
	if d >= limit {
		t.Slow++
	}
}
func (t timings) average() float64 { return float64(t.Total) / float64(max(1, t.Count)) / 1e6 }

type resourceSample struct {
	At             int64
	DB, Heap, Disk int64
	CPU            float64
}
type backupEvent struct {
	At               int64
	Trigger, Failure string
}
type metricsHistory struct {
	Samples []resourceSample
	Backups []backupEvent
}
type siteMetrics struct {
	mu                sync.Mutex
	save              sync.Mutex
	history           metricsHistory
	requests          timings
	queries           map[string]timings
	cpuTotal, cpuIdle uint64
}

func (m *siteMetrics) request(d time.Duration, status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests.add(d, 500*time.Millisecond)
	if status >= 500 {
		m.requests.Errors++
	}
}
func (m *siteMetrics) query(label string, start time.Time) {
	d := time.Since(start)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.queries == nil {
		m.queries = map[string]timings{}
	}
	t := m.queries[label]
	t.add(d, 100*time.Millisecond)
	m.queries[label] = t
}
func (a *App) metricsPath() string { return filepath.Join(a.Cfg.BaseDir, "data", "metrics.json") }
func (a *App) loadMetrics() {
	data, err := os.ReadFile(a.metricsPath())
	if err != nil {
		return
	}
	var h metricsHistory
	if err := json.Unmarshal(data, &h); err != nil {
		log.Printf("读取监控历史失败 %v", err)
		return
	}
	a.metrics.history = h
}
func (a *App) persistMetrics() {
	if a.Cfg.BaseDir == "" {
		return
	}
	m := &a.metrics
	m.save.Lock()
	defer m.save.Unlock()
	m.mu.Lock()
	h := metricsHistory{Samples: slices.Clone(m.history.Samples), Backups: slices.Clone(m.history.Backups)}
	m.mu.Unlock()
	if err := writeJSONAtomic(a.metricsPath(), h, 0600); err != nil {
		log.Printf("保存监控数据失败 %v", err)
	}
}
func (a *App) recordBackupEvent(trigger string, err error) {
	event := backupEvent{At: time.Now().Unix(), Trigger: trigger}
	if err != nil {
		event.Failure = truncate(err.Error(), 200)
		log.Printf("备份失败 %s %v", trigger, err)
	}
	m := &a.metrics
	m.mu.Lock()
	events := append(m.history.Backups, event)
	m.history.Backups = events[max(0, len(events)-100):]
	m.mu.Unlock()
	a.persistMetrics()
}

func (a *App) sampleResources() {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	s := resourceSample{At: time.Now().Unix(), Heap: int64(mem.HeapAlloc), CPU: -1, Disk: -1}
	if err := a.DB.QueryRow("SELECT page_count*page_size FROM pragma_page_count(),pragma_page_size()").Scan(&s.DB); err != nil {
		return
	}
	if _, used, _, ok := diskUsage(a.Cfg.BaseDir); ok {
		s.Disk = used
	}
	total, idle := cpuTimes()
	m := &a.metrics
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cpuTotal > 0 && total > m.cpuTotal && idle >= m.cpuIdle {
		s.CPU = max(0.0, 100-100*float64(idle-m.cpuIdle)/float64(total-m.cpuTotal))
	}
	m.cpuTotal, m.cpuIdle = total, idle
	samples := append(m.history.Samples, s)
	samples = samples[max(0, len(samples)-289):]
	for len(samples) > 1 && samples[0].At < s.At-86400 {
		samples = samples[1:]
	}
	m.history.Samples = samples
}

func (a *App) metricsLoop() {
	a.sampleResources()
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-a.stop:
			return
		case <-t.C:
			a.sampleResources()
			a.persistMetrics()
		}
	}
}

func (a *App) backupHealth(alertOnly bool) string {
	m := &a.metrics
	m.mu.Lock()
	events := slices.Clone(m.history.Backups)
	m.mu.Unlock()
	if len(events) == 0 {
		if alertOnly {
			return ""
		}
		return `<p class="meta">暂无备份记录</p>`
	}
	n := 0
	for _, ev := range events {
		if ev.Failure == "" {
			n++
		}
	}
	var out string
	if !alertOnly {
		out = fmt.Sprintf(`<p class="meta">最近 %d 次备份成功 %d 次，成功率 %.1f%%</p>`, len(events), n, float64(n)*100/float64(len(events)))
	}
	seen := map[string]bool{}
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if seen[ev.Trigger] {
			continue
		}
		seen[ev.Trigger] = true
		if ev.Failure != "" {
			out += `<p class="err" role="alert">` + esc(time.Unix(ev.At, 0).Format("01-02 15:04")+" "+ev.Trigger+"备份失败，"+ev.Failure) + ` <a href="/admin/backup">检查备份</a></p>`
		}
	}
	return out
}

func trendHTML(name string, values []float64, percent bool) string {
	if len(values) == 0 {
		return `<div class="sys-fact"><span>` + name + `</span><b>等待采样</b></div>`
	}
	format := func(v float64) string {
		if percent {
			return fmt.Sprintf("%.1f%%", v)
		}
		return humanSize(int64(v))
	}
	lo, hi := slices.Min(values), slices.Max(values)
	var points strings.Builder
	for i, v := range values {
		fmt.Fprintf(&points, "%.1f,%.1f ", 2+196*float64(i)/float64(max(1, len(values)-1)), 36-32*(v-lo)/max(1.0, hi-lo))
	}
	last := values[len(values)-1]
	delta := last - values[0]
	growth := "持平"
	if delta > 0 {
		growth = "+" + format(delta)
	} else if delta < 0 {
		growth = "−" + format(-delta)
	}
	if percent {
		growth = "峰值 " + format(hi)
	}
	return `<div class="sys-fact"><span>` + name + `</span><b>` + format(last) + `</b><svg width="100%" height="40" viewBox="0 0 200 40" aria-hidden="true"><polyline fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" points="` + points.String() + `"/></svg><i>` + growth + `</i></div>`
}
func (a *App) metricsHTML() string {
	m := &a.metrics
	m.mu.Lock()
	req := m.requests
	samples := slices.Clone(m.history.Samples)
	names := make([]string, 0, len(m.queries))
	queries := map[string]timings{}
	for k, v := range m.queries {
		names = append(names, k)
		queries[k] = v
	}
	m.mu.Unlock()
	sort.Strings(names)
	var db, heap, disk, cpu []float64
	for _, s := range samples {
		db = append(db, float64(s.DB))
		heap = append(heap, float64(s.Heap))
		if s.Disk >= 0 {
			disk = append(disk, float64(s.Disk))
		}
		if s.CPU >= 0 {
			cpu = append(cpu, s.CPU)
		}
	}
	var b strings.Builder
	b.WriteString(`<section class="panel"><h2>运行趋势</h2><p class="meta">每 5 分钟采样，保留最近 24 小时。变化量从首个样本算起。</p><div class="sys-facts ops-trends">`)
	b.WriteString(trendHTML("数据库", db, false) + trendHTML("Go 堆内存", heap, false) + trendHTML("磁盘已用", disk, false) + trendHTML("主机 CPU", cpu, true))
	b.WriteString(`</div>` + a.backupHealth(false))
	fmt.Fprintf(&b, `<h3>本次启动以来</h3><p class="meta">请求 %d 次 · 平均 %.2f ms · 最慢 %.2f ms · ≥ 500 ms 共 %d 次 · 5xx 共 %d 次</p>`, req.Count, req.average(), float64(req.Max)/1e6, req.Slow, req.Errors)
	b.WriteString(`<h3>主要查询耗时</h3><div style="overflow:auto"><table><thead><tr><th>操作</th><th>次数</th><th>平均 ms</th><th>最长 ms</th><th>≥ 100 ms</th></tr></thead><tbody>`)
	for _, k := range names {
		v := queries[k]
		fmt.Fprintf(&b, `<tr><td>%s</td><td>%d</td><td>%.2f</td><td>%.2f</td><td>%d</td></tr>`, esc(k), v.Count, v.average(), float64(v.Max)/1e6, v.Slow)
	}
	b.WriteString(`</tbody></table></div></section>`)
	return b.String()
}
