package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func (a *App) handleSend(w http.ResponseWriter, r *http.Request) {
	peerID := strings.TrimSpace(r.URL.Query().Get("to"))
	a.mu.RLock()
	target := a.peers[peerID]
	if target != nil {
		copied := *target
		target = &copied
	}
	senderID, senderName := a.selfID, a.name
	a.mu.RUnlock()
	if target == nil {
		writeError(w, http.StatusNotFound, "设备已离线或不存在")
		return
	}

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
	if _, err := sanitizeRelPath(decodedPath); err != nil {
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

	outReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "http://"+target.Address+"/api/receive", r.Body)
	if err != nil {
		writeError(w, http.StatusBadGateway, "无法连接到设备「"+target.Name+"」")
		return
	}
	outReq.ContentLength = size
	outReq.Header.Set("Content-Type", "application/octet-stream")
	outReq.Header.Set("X-Fileyi-Path", rawPath)
	outReq.Header.Set("X-Fileyi-Size", sizeStr)
	outReq.Header.Set("X-Fileyi-Sender-Id", senderID)
	outReq.Header.Set("X-Fileyi-Sender-Name", url.PathEscape(senderName))

	a.proxyRequest(w, r, outReq, target.Name)
}

func (a *App) handleSendText(w http.ResponseWriter, r *http.Request) {
	var req struct {
		To   string `json:"to"`
		Text string `json:"text"`
	}
	if err := decodeJSON(r, 64<<10, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	text, err := cleanMessageText(req.Text)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	to := strings.TrimSpace(req.To)
	a.mu.RLock()
	target := a.peers[to]
	if target != nil {
		copied := *target
		target = &copied
	}
	senderID, senderName := a.selfID, a.name
	a.mu.RUnlock()
	if target == nil {
		writeError(w, http.StatusNotFound, "设备已离线或不存在")
		return
	}

	payload, err := json.Marshal(map[string]string{
		"text":       text,
		"senderId":   senderID,
		"senderName": senderName,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "文字编码失败")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	outReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+target.Address+"/api/receive-text", strings.NewReader(string(payload)))
	if err != nil {
		writeError(w, http.StatusBadGateway, "无法连接到设备「"+target.Name+"」")
		return
	}
	outReq.Header.Set("Content-Type", "application/json")
	a.proxyRequest(w, r, outReq, target.Name)
}

func (a *App) proxyRequest(w http.ResponseWriter, r *http.Request, outReq *http.Request, peerName string) {
	resp, err := a.client.Do(outReq)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		writeError(w, http.StatusBadGateway, "无法连接到设备「"+peerName+"」，请确认对方在线且网络互通")
		return
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if r.Context().Err() != nil {
			return
		}
		writeError(w, http.StatusBadGateway, "设备「"+peerName+"」响应中断")
		return
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(resp.StatusCode)
		if len(body) > 0 {
			_, _ = w.Write(body)
		} else {
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
		return
	}
	var parsed struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error != "" {
		writeError(w, resp.StatusCode, parsed.Error)
		return
	}
	writeError(w, resp.StatusCode, "设备「"+peerName+"」处理失败（HTTP "+strconv.Itoa(resp.StatusCode)+"）")
}
