package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"fileyi/internal/discovery"
)

func (a *App) routes() {
	fileServer := http.FileServer(http.FS(a.webFS))

	a.mux.Handle("GET /static/", http.StripPrefix("/static/", fileServer))
	a.mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		index, err := fs.ReadFile(a.webFS, "index.html")
		if err != nil {
			http.Error(w, "页面资源缺失", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})

	a.mux.HandleFunc("GET /api/state", a.handleState)
	a.mux.HandleFunc("GET /api/events", a.handleEvents)
	a.mux.HandleFunc("GET /api/info", a.handleInfo)
	a.mux.HandleFunc("POST /api/settings", a.handleSettings)
	a.mux.HandleFunc("POST /api/peers", a.handleAddPeer)
	a.mux.HandleFunc("POST /api/peers/remove", a.handleRemovePeer)
	a.mux.HandleFunc("POST /api/send", a.handleSend)
	a.mux.HandleFunc("POST /api/receive", a.handleReceive)
	a.mux.HandleFunc("POST /api/text", a.handleSendText)
	a.mux.HandleFunc("POST /api/receive-text", a.handleReceiveText)
	a.mux.HandleFunc("GET /api/inbox/{id}", a.handleDownload)
	a.mux.HandleFunc("POST /api/inbox/remove", a.handleRemoveInbox)
	a.mux.HandleFunc("POST /api/inbox/clear", a.handleClearInbox)
	a.mux.HandleFunc("POST /api/messages/remove", a.handleRemoveMessage)
	a.mux.HandleFunc("POST /api/messages/clear", a.handleClearMessages)
	a.mux.HandleFunc("POST /api/open-inbox", a.handleOpenInbox)
	a.mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "接口不存在")
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func decodeJSON(r *http.Request, limit int64, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, limit))
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func (a *App) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.snapshot())
}

func (a *App) handleInfo(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	name := a.name
	a.mu.RUnlock()
	writeJSON(w, http.StatusOK, InfoResponse{
		ID:       a.selfID,
		Name:     name,
		OS:       runtime.GOOS,
		Version:  a.version,
		Port:     a.opts.Port,
		Protocol: discovery.Magic,
	})
}

func (a *App) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "当前连接不支持实时推送")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")

	ch := a.hub.Subscribe()
	defer a.hub.Unsubscribe(ch)

	initial, err := json.Marshal(a.snapshot())
	if err != nil {
		return
	}
	if _, err := fmt.Fprintf(w, "retry: 1500\nevent: state\ndata: %s\n\n", initial); err != nil {
		return
	}
	flusher.Flush()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-a.done:
			return
		case msg := <-ch:
			if _, err := w.Write(msg); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  *string `json:"name"`
		Inbox *string `json:"inbox"`
	}
	if err := decodeJSON(r, 32<<10, &req); err != nil {
		writeError(w, http.StatusBadRequest, "设置内容格式错误")
		return
	}
	if req.Name == nil && req.Inbox == nil {
		writeError(w, http.StatusBadRequest, "没有需要保存的更改")
		return
	}

	var newName string
	var err error
	if req.Name != nil {
		newName, err = validateDeviceName(*req.Name)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	var newInbox string
	if req.Inbox != nil {
		newInbox, err = prepareInbox(*req.Inbox)
		if err != nil {
			writeError(w, http.StatusBadRequest, "接收文件夹不可用："+err.Error())
			return
		}
	}

	a.mu.Lock()
	oldName, oldInbox := a.name, a.inbox
	if req.Name != nil {
		a.name = newName
	}
	if req.Inbox != nil {
		a.inbox = newInbox
	}
	if err := a.saveLocked(); err != nil {
		a.name, a.inbox = oldName, oldInbox
		a.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "保存设置失败，请检查配置目录权限")
		return
	}
	svc := a.discoverySvc
	nameChanged := req.Name != nil && oldName != newName
	a.mu.Unlock()

	if nameChanged && svc != nil {
		svc.SetName(newName)
	}
	a.BroadcastState()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleAddPeer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Address string `json:"address"`
	}
	if err := decodeJSON(r, 8<<10, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	addr, baseURL, err := normalizePeerAddress(req.Address, discovery.DefaultHTTPPort)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	info, err := a.probePeer(ctx, baseURL)
	if err != nil {
		writeError(w, http.StatusBadGateway, "无法连接到该设备，请检查地址、端口和对方的防火墙设置")
		return
	}
	infoID := sanitizeToken(info.ID)
	if infoID == "" {
		writeError(w, http.StatusBadGateway, "对方返回的设备信息无效")
		return
	}
	if infoID == a.selfID {
		writeError(w, http.StatusBadRequest, "不能添加本机地址")
		return
	}
	host, port := splitHostPort(addr)
	p := &peer{
		ID:      infoID,
		Name:    sanitizeRemoteName(info.Name, "fileYi 设备"),
		OS:      sanitizeShort(info.OS, 20),
		Version: sanitizeShort(info.Version, 20),
		IP:      host,
		Port:    port,
		Address: addr,
	}
	view := a.registerManualPeer(addr, p)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "peer": view})
}

func (a *App) registerManualPeer(addr string, p *peer) PeerView {
	a.mu.Lock()
	if !containsString(a.manualAddrs, addr) {
		a.manualAddrs = append(a.manualAddrs, addr)
		sort.Strings(a.manualAddrs)
	}
	now := time.Now()
	if existing, ok := a.peers[p.ID]; ok {
		existing.Name = p.Name
		existing.OS = p.OS
		existing.Version = p.Version
		existing.IP = p.IP
		existing.Port = p.Port
		existing.Address = p.Address
		existing.Manual = true
		existing.LastSeen = now
		p = existing
	} else {
		p.Manual = true
		p.LastSeen = now
		a.peers[p.ID] = p
	}
	view := peerToView(p)
	if err := a.saveLocked(); err != nil {
		a.warn("保存手动设备失败: %v", err)
	}
	a.mu.Unlock()

	a.BroadcastState()
	return view
}

func (a *App) handleRemovePeer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Address string `json:"address"`
	}
	if err := decodeJSON(r, 8<<10, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	canonical, _, err := normalizePeerAddress(req.Address, discovery.DefaultHTTPPort)
	if err != nil {
		canonical = strings.TrimSpace(req.Address)
	}
	if canonical == "" {
		writeError(w, http.StatusBadRequest, "地址不能为空")
		return
	}

	a.mu.Lock()
	changed := false
	kept := make([]string, 0, len(a.manualAddrs))
	for _, addr := range a.manualAddrs {
		if addr == canonical {
			changed = true
			continue
		}
		kept = append(kept, addr)
	}
	a.manualAddrs = kept
	for id, p := range a.peers {
		if p.Manual && p.Address == canonical {
			delete(a.peers, id)
			changed = true
		}
	}
	if changed {
		if err := a.saveLocked(); err != nil {
			a.warn("保存手动设备失败: %v", err)
		}
	}
	a.mu.Unlock()
	if changed {
		a.BroadcastState()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func peerToView(p *peer) PeerView {
	return PeerView{
		ID:      p.ID,
		Name:    p.Name,
		OS:      p.OS,
		Version: p.Version,
		IP:      p.IP,
		Port:    p.Port,
		Address: p.Address,
		Manual:  p.Manual,
	}
}

type peerInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	OS      string `json:"os"`
	Version string `json:"version"`
	Port    int    `json:"port"`
}

func (a *App) probePeer(ctx context.Context, baseURL string) (*peerInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/info", nil)
	if err != nil {
		return nil, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	var info peerInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return nil, err
	}
	if sanitizeToken(info.ID) == "" {
		return nil, errors.New("missing peer identity")
	}
	return &info, nil
}

func (a *App) handleDownload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a.mu.RLock()
	var rec *InboundRecord
	for i := range a.history {
		if a.history[i].ID == id {
			copied := a.history[i]
			rec = &copied
			break
		}
	}
	a.mu.RUnlock()
	if rec == nil {
		writeError(w, http.StatusNotFound, "接收记录不存在")
		return
	}
	f, err := os.Open(rec.SavedPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "文件已被移动或删除")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "文件不可用")
		return
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": rec.Name})
	if disposition == "" {
		disposition = `attachment; filename="download"`
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", disposition)
	http.ServeContent(w, r, rec.Name, info.ModTime(), f)
}

func (a *App) handleRemoveInbox(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(r, 8<<10, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		writeError(w, http.StatusBadRequest, "缺少记录 ID")
		return
	}

	a.mu.Lock()
	removed := false
	kept := make([]InboundRecord, 0, len(a.history))
	for _, rec := range a.history {
		if rec.ID == id {
			removed = true
			continue
		}
		kept = append(kept, rec)
	}
	if !removed {
		a.mu.Unlock()
		writeError(w, http.StatusNotFound, "接收记录不存在")
		return
	}
	a.history = kept
	if err := a.saveLocked(); err != nil {
		a.warn("保存接收记录失败: %v", err)
	}
	a.mu.Unlock()

	a.BroadcastState()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleClearInbox(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	removed := len(a.history)
	a.history = []InboundRecord{}
	if err := a.saveLocked(); err != nil {
		a.warn("保存接收记录失败: %v", err)
	}
	a.mu.Unlock()

	a.BroadcastState()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
}

func (a *App) handleRemoveMessage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(r, 8<<10, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		writeError(w, http.StatusBadRequest, "缺少记录 ID")
		return
	}

	a.mu.Lock()
	removed := false
	kept := make([]TextRecord, 0, len(a.messages))
	for _, msg := range a.messages {
		if msg.ID == id {
			removed = true
			continue
		}
		kept = append(kept, msg)
	}
	if !removed {
		a.mu.Unlock()
		writeError(w, http.StatusNotFound, "文字记录不存在")
		return
	}
	a.messages = kept
	if err := a.saveLocked(); err != nil {
		a.warn("保存文字记录失败: %v", err)
	}
	a.mu.Unlock()

	a.BroadcastState()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleClearMessages(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	removed := len(a.messages)
	a.messages = []TextRecord{}
	if err := a.saveLocked(); err != nil {
		a.warn("保存文字记录失败: %v", err)
	}
	a.mu.Unlock()

	a.BroadcastState()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
}

func (a *App) handleOpenInbox(w http.ResponseWriter, r *http.Request) {
	inbox := a.inboxPath()
	if err := openFolder(inbox); err != nil {
		writeError(w, http.StatusInternalServerError, "无法打开文件夹："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func cleanMessageText(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("文字内容无效")
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("文字内容不能为空")
	}
	if utf8.RuneCountInString(s) > 5000 {
		return "", errors.New("文字过长，最多 5000 个字符")
	}
	for _, r := range s {
		if r == 0 || (unicode.IsControl(r) && r != '\n' && r != '\t') {
			return "", errors.New("文字内容包含非法字符")
		}
	}
	return s, nil
}

func decodeHeaderText(raw string) string {
	decoded, err := url.PathUnescape(raw)
	if err != nil {
		return ""
	}
	return sanitizeRemoteName(decoded, "")
}
