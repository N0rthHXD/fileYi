package app

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type progressReader struct {
	r          io.Reader
	onProgress func(int64)
	read       int64
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.read += int64(n)
		p.onProgress(p.read)
	}
	return n, err
}

func (a *App) handleReceive(w http.ResponseWriter, r *http.Request) {
	rawPath := r.Header.Get("X-Fileyi-Path")
	if rawPath == "" || len(rawPath) > 16384 {
		writeError(w, http.StatusBadRequest, "缺少文件路径")
		return
	}
	decodedPath, err := url.PathUnescape(rawPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, "文件路径编码无效")
		return
	}
	rel, err := sanitizeRelPath(decodedPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sizeStr := r.Header.Get("X-Fileyi-Size")
	size, err := strconv.ParseInt(sizeStr, 10, 64)
	if err != nil || size < 0 {
		writeError(w, http.StatusBadRequest, "文件大小无效")
		return
	}
	if r.ContentLength >= 0 && r.ContentLength != size {
		writeError(w, http.StatusBadRequest, "文件大小不匹配")
		return
	}
	sender := decodeHeaderText(r.Header.Get("X-Fileyi-Sender-Name"))
	if sender == "" {
		sender = "未知设备"
	}
	senderID := sanitizeToken(r.Header.Get("X-Fileyi-Sender-Id"))
	id := randomID(12)

	inbox := a.inboxPath()
	dir := inbox
	if sub := filepath.Dir(rel); sub != "." {
		dir = filepath.Join(inbox, sub)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "无法创建接收文件夹")
		return
	}

	a.mu.Lock()
	finalPath := uniqueDestination(dir, filepath.Base(rel), a.reserved)
	a.reserved[finalPath] = struct{}{}
	tmpPath := filepath.Join(dir, ".fileyi-"+id+".part")
	f, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		delete(a.reserved, finalPath)
		a.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "无法写入接收文件夹")
		return
	}
	now := time.Now()
	savedRel := rel
	if relFromInbox, relErr := filepath.Rel(inbox, finalPath); relErr == nil {
		savedRel = relFromInbox
	}
	act := &activeTransfer{
		ActiveIncoming: ActiveIncoming{
			ID:        id,
			Name:      filepath.Base(finalPath),
			RelPath:   filepath.ToSlash(savedRel),
			Size:      size,
			Sender:    sender,
			SenderID:  senderID,
			StartedAt: now,
		},
		TempPath:     tmpPath,
		FinalPath:    finalPath,
		lastSampleAt: now,
	}
	a.active[id] = act
	a.lastProgressBroadcast = now
	a.mu.Unlock()
	a.BroadcastState()

	fail := func(message string) {
		_ = os.Remove(tmpPath)
		a.mu.Lock()
		delete(a.active, id)
		delete(a.reserved, finalPath)
		a.mu.Unlock()
		a.BroadcastState()
		if r.Context().Err() == nil {
			writeError(w, http.StatusBadRequest, message)
		}
	}

	pr := &progressReader{r: r.Body, onProgress: func(n int64) { a.updateProgress(id, n) }}
	written, copyErr := io.CopyBuffer(f, pr, make([]byte, 1<<20))
	closeErr := f.Close()
	if copyErr == nil && closeErr != nil {
		copyErr = closeErr
	}
	if copyErr == nil && written != size {
		copyErr = fmt.Errorf("文件大小不匹配：期望 %d 字节，实际收到 %d 字节", size, written)
	}
	if copyErr != nil {
		message := "接收中断：" + copyErr.Error()
		if r.Context().Err() != nil {
			message = "接收已取消"
		}
		fail(message)
		return
	}

	a.mu.Lock()
	final := finalPath
	delete(a.reserved, finalPath)
	if _, statErr := os.Lstat(final); statErr == nil {
		final = uniqueDestination(filepath.Dir(finalPath), filepath.Base(finalPath), a.reserved)
	}
	renameErr := os.Rename(tmpPath, final)
	if renameErr != nil {
		delete(a.active, id)
		a.mu.Unlock()
		_ = os.Remove(tmpPath)
		a.BroadcastState()
		writeError(w, http.StatusInternalServerError, "保存文件失败")
		return
	}
	delete(a.active, id)
	savedRel, _ = filepath.Rel(inbox, final)
	rec := InboundRecord{
		ID:         id,
		Name:       filepath.Base(final),
		RelPath:    filepath.ToSlash(savedRel),
		SavedPath:  final,
		Size:       size,
		Sender:     sender,
		SenderID:   senderID,
		ReceivedAt: time.Now(),
	}
	a.history = append([]InboundRecord{rec}, a.history...)
	if len(a.history) > maxHistory {
		a.history = a.history[:maxHistory]
	}
	if err := a.saveLocked(); err != nil {
		a.warn("保存接收记录失败: %v", err)
	}
	a.mu.Unlock()

	a.BroadcastState()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "file": rec})
}

func (a *App) updateProgress(id string, received int64) {
	now := time.Now()
	broadcast := false
	a.mu.Lock()
	if at := a.active[id]; at != nil {
		at.Received = received
		elapsed := now.Sub(at.lastSampleAt).Seconds()
		if elapsed >= 0.2 {
			instant := float64(received-at.lastSampleBytes) / elapsed
			if instant < 0 {
				instant = 0
			}
			if at.Speed == 0 {
				at.Speed = instant
			} else {
				at.Speed = at.Speed*0.55 + instant*0.45
			}
			at.lastSampleAt = now
			at.lastSampleBytes = received
		}
		if now.Sub(a.lastProgressBroadcast) >= 120*time.Millisecond {
			a.lastProgressBroadcast = now
			broadcast = true
		}
	}
	a.mu.Unlock()
	if broadcast {
		a.BroadcastState()
	}
}

func (a *App) handleReceiveText(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text       string `json:"text"`
		SenderID   string `json:"senderId"`
		SenderName string `json:"senderName"`
	}
	if err := decodeJSON(r, 64<<10, &req); err != nil {
		writeError(w, http.StatusBadRequest, "文字内容格式错误")
		return
	}
	text, err := cleanMessageText(req.Text)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sender := sanitizeRemoteName(req.SenderName, "未知设备")
	senderID := sanitizeToken(req.SenderID)
	rec := TextRecord{
		ID:         randomID(12),
		Text:       text,
		Sender:     sender,
		SenderID:   senderID,
		ReceivedAt: time.Now(),
	}
	a.mu.Lock()
	a.messages = append([]TextRecord{rec}, a.messages...)
	if len(a.messages) > maxMessages {
		a.messages = a.messages[:maxMessages]
	}
	if err := a.saveLocked(); err != nil {
		a.warn("保存文字记录失败: %v", err)
	}
	a.mu.Unlock()

	a.BroadcastState()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": rec})
}
