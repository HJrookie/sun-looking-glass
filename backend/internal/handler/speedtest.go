package handler

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"sun-looking-glass/internal/middleware"
)

const (
	randomBufSize    = 4 * 1024 * 1024 // 4MB 内存随机池，零磁盘IO
	writeChunkSize   = 256 * 1024      // 256KB 分片写入
	defaultDownBytes = 25 * 1024 * 1024
	maxDownBytes     = 2 * 1024 * 1024 * 1024 // 单次 /api/download 最大 2GB
	maxUploadBytes   = 128 * 1024 * 1024      // 单次上传最大 128MB
)

var staticFileSizes = map[string]int64{
	"10MB.bin":  10 * 1024 * 1024,
	"50MB.bin":  50 * 1024 * 1024,
	"100MB.bin": 100 * 1024 * 1024,
	"500MB.bin": 500 * 1024 * 1024,
	"1GB.bin":   1024 * 1024 * 1024,
}

type SpeedTestHandler struct {
	guard     *middleware.Guard
	randomBuf []byte
	upgrader  websocket.Upgrader
}

func NewSpeedTestHandler(guard *middleware.Guard) (*SpeedTestHandler, error) {
	buf := make([]byte, randomBufSize)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return nil, err
	}
	return &SpeedTestHandler{
		guard:     guard,
		randomBuf: buf,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}, nil
}

func (h *SpeedTestHandler) HandlePing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"server_ts": time.Now().UnixMilli(),
	})
}

func (h *SpeedTestHandler) HandleWSPing(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	for {
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		msgType, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var payload map[string]any
		if json.Unmarshal(msg, &payload) == nil {
			payload["server_ts"] = time.Now().UnixMilli()
			out, _ := json.Marshal(payload)
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, out); err != nil {
				return
			}
		} else {
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(msgType, msg); err != nil {
				return
			}
		}
	}
}

func (h *SpeedTestHandler) HandleChunk(w http.ResponseWriter, r *http.Request) {
	cfg := h.guard.Config()
	if !cfg.Security.EnableSpeedtest {
		middleware.WriteJSONError(w, http.StatusForbidden, "speedtest_disabled", "当前节点已关闭测速接口，仅开放延迟与路由诊断。")
		return
	}
	ip, release, ok := h.guard.CheckAccessWithOpts(w, r, middleware.AccessOptions{
		Heavy:          false,
		RequireSession: cfg.Security.RequireSessionTicket,
		RateLimit:      true,
	})
	if !ok {
		return
	}
	defer release()

	size := int64(50 * 1024)
	if raw := r.URL.Query().Get("bytes"); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			size = parsed
		}
	}
	if size > 2*1024*1024 {
		size = 2 * 1024 * 1024
	}
	h.streamRandom(w, r, ip, size, false, "")
}

func (h *SpeedTestHandler) HandleDownload(w http.ResponseWriter, r *http.Request) {
	cfg := h.guard.Config()
	if !cfg.Security.EnableSpeedtest {
		middleware.WriteJSONError(w, http.StatusForbidden, "speedtest_disabled", "当前节点处于安全模式，已禁用下载测速。")
		return
	}
	ip, release, ok := h.guard.CheckAccess(w, r, true)
	if !ok {
		return
	}
	defer release()

	maxReqBytes := cfg.Security.MaxDownloadMBPerReq * 1024 * 1024
	if maxReqBytes <= 0 || maxReqBytes > maxDownBytes {
		maxReqBytes = maxDownBytes
	}

	size := int64(defaultDownBytes)
	if raw := r.URL.Query().Get("bytes"); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			size = parsed
		}
	}
	if size > maxReqBytes {
		size = maxReqBytes
	}
	h.streamRandom(w, r, ip, size, false, "")
}

func (h *SpeedTestHandler) HandleStaticFile(w http.ResponseWriter, r *http.Request) {
	cfg := h.guard.Config()
	if !cfg.Security.EnableSpeedtest || !cfg.Security.EnableStaticFiles {
		middleware.WriteJSONError(w, http.StatusForbidden, "static_files_disabled", "当前节点未开放直链大文件下载（防止被恶意刷流量）。")
		return
	}
	name := r.PathValue("name")
	size, exists := staticFileSizes[name]
	if !exists {
		http.NotFound(w, r)
		return
	}
	ip, release, ok := h.guard.CheckAccessWithOpts(w, r, middleware.AccessOptions{
		Heavy:          true,
		RequireSession: false,
		RateLimit:      true,
	})
	if !ok {
		return
	}
	defer release()

	h.streamRandom(w, r, ip, size, true, name)
}

func (h *SpeedTestHandler) streamRandom(w http.ResponseWriter, r *http.Request, ip string, totalBytes int64, attachment bool, filename string) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Encoding", "identity")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Content-Length", strconv.FormatInt(totalBytes, 10))
	if attachment && filename != "" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	}

	flusher, canFlush := w.(http.Flusher)
	remaining := totalBytes
	offset := 0
	chunksSinceCheck := 0

	for remaining > 0 {
		select {
		case <-r.Context().Done():
			return
		default:
		}

		toWrite := int64(writeChunkSize)
		if remaining < toWrite {
			toWrite = remaining
		}
		if offset+int(toWrite) > randomBufSize {
			toWrite = int64(randomBufSize - offset)
			if remaining < toWrite {
				toWrite = remaining
			}
		}

		n, err := w.Write(h.randomBuf[offset : offset+int(toWrite)])
		if n > 0 {
			h.guard.AddTraffic(ip, int64(n))
			remaining -= int64(n)
			offset = (offset + n) % randomBufSize
		}
		if err != nil {
			return
		}
		h.guard.WaitEgress(r.Context(), int64(n))
		if canFlush && chunksSinceCheck%4 == 0 {
			flusher.Flush()
		}
		chunksSinceCheck++
		if chunksSinceCheck%8 == 0 && h.guard.IsDailyQuotaExceeded() {
			return
		}
	}
}

func (h *SpeedTestHandler) HandleUpload(w http.ResponseWriter, r *http.Request) {
	cfg := h.guard.Config()
	if !cfg.Security.EnableSpeedtest {
		middleware.WriteJSONError(w, http.StatusForbidden, "speedtest_disabled", "当前节点处于安全模式，已禁用上传测速。")
		return
	}
	ip, release, ok := h.guard.CheckAccess(w, r, true)
	if !ok {
		return
	}
	defer release()

	maxUpBytes := cfg.Security.MaxUploadMBPerReq * 1024 * 1024
	if maxUpBytes <= 0 || maxUpBytes > maxUploadBytes {
		maxUpBytes = maxUploadBytes
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpBytes)
	buf := make([]byte, 64*1024)
	var total int64

	for {
		n, err := r.Body.Read(buf)
		if n > 0 {
			total += int64(n)
			h.guard.AddTraffic(ip, int64(n))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			if strings.Contains(err.Error(), "request body too large") {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":      false,
					"error":   "payload_too_large",
					"message": "上传包体超出单次最大限制",
				})
				return
			}
			return
		}
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    true,
		"bytes": total,
	})
}
