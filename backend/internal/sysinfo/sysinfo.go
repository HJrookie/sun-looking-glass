package sysinfo

import (
	"context"
	"math"
	"runtime"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
)

type Vitals struct {
	OS         string  `json:"os"`
	Arch       string  `json:"arch"`
	CPUPercent float64 `json:"cpu_percent"`
	CPUSteal   float64 `json:"cpu_steal"`
	MemPercent float64 `json:"mem_percent"`
	MemUsedMB  uint64  `json:"mem_used_mb"`
	MemTotalMB uint64  `json:"mem_total_mb"`
	Load1      float64 `json:"load1"`
	NetRxMbps  float64 `json:"net_rx_mbps"`
	NetTxMbps  float64 `json:"net_tx_mbps"`
	Timestamp  int64   `json:"ts"`
}

type Collector struct {
	mu          sync.RWMutex
	latest      Vitals
	prevCPU     *cpu.TimesStat
	prevNetRx   uint64
	prevNetTx   uint64
	prevNetTime time.Time
}

func NewCollector() *Collector {
	c := &Collector{
		latest: Vitals{
			OS:        runtime.GOOS,
			Arch:      runtime.GOARCH,
			Timestamp: time.Now().UnixMilli(),
		},
	}
	c.initBaseline()
	return c
}

func (c *Collector) initBaseline() {
	if times, err := cpu.Times(false); err == nil && len(times) > 0 {
		t := times[0]
		c.prevCPU = &t
	}
	if counters, err := net.IOCounters(false); err == nil && len(counters) > 0 {
		c.prevNetRx = counters[0].BytesRecv
		c.prevNetTx = counters[0].BytesSent
		c.prevNetTime = time.Now()
	}
	c.sampleOnce()
}

func (c *Collector) Start(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Second)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.sampleOnce()
			}
		}
	}()
}

func (c *Collector) Latest() Vitals {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.latest
}

func (c *Collector) sampleOnce() {
	v := Vitals{
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Timestamp: time.Now().UnixMilli(),
	}

	if times, err := cpu.Times(false); err == nil && len(times) > 0 {
		cur := times[0]
		if c.prevCPU != nil {
			prev := *c.prevCPU
			total := (cur.User - prev.User) +
				(cur.System - prev.System) +
				(cur.Idle - prev.Idle) +
				(cur.Nice - prev.Nice) +
				(cur.Iowait - prev.Iowait) +
				(cur.Irq - prev.Irq) +
				(cur.Softirq - prev.Softirq) +
				(cur.Steal - prev.Steal)
			if total > 0 {
				idleDelta := cur.Idle - prev.Idle
				cpuPct := ((total - idleDelta) / total) * 100
				stealPct := ((cur.Steal - prev.Steal) / total) * 100
				v.CPUPercent = clampRound(cpuPct)
				v.CPUSteal = clampRound(stealPct)
			}
		}
		c.prevCPU = &cur
	}

	if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
		v.MemPercent = clampRound(vm.UsedPercent)
		v.MemUsedMB = vm.Used / (1024 * 1024)
		v.MemTotalMB = vm.Total / (1024 * 1024)
	}

	if avg, err := load.Avg(); err == nil && avg != nil {
		v.Load1 = math.Round(avg.Load1*100) / 100
	}

	now := time.Now()
	if counters, err := net.IOCounters(false); err == nil && len(counters) > 0 {
		rx := counters[0].BytesRecv
		tx := counters[0].BytesSent
		if !c.prevNetTime.IsZero() {
			dt := now.Sub(c.prevNetTime).Seconds()
			if dt > 0 && rx >= c.prevNetRx && tx >= c.prevNetTx {
				v.NetRxMbps = math.Round((float64(rx-c.prevNetRx)*8/dt/1e6)*100) / 100
				v.NetTxMbps = math.Round((float64(tx-c.prevNetTx)*8/dt/1e6)*100) / 100
			}
		}
		c.prevNetRx = rx
		c.prevNetTx = tx
		c.prevNetTime = now
	}

	c.mu.Lock()
	c.latest = v
	c.mu.Unlock()
}

func clampRound(val float64) float64 {
	if val < 0 {
		val = 0
	}
	if val > 100 {
		val = 100
	}
	return math.Round(val*10) / 10
}
