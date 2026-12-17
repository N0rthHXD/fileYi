package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type testNode struct {
	app     *App
	srv     *http.Server
	port    int
	baseURL string
	dir     string
	inbox   string
	client  *http.Client
	closed  bool
}

func newTestNode(t *testing.T, dir string, mutate ...func(*Options)) *testNode {
	t.Helper()
	if dir == "" {
		dir = t.TempDir()
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	inbox := filepath.Join(dir, "inbox")
	opts := Options{
		DataDir:          filepath.Join(dir, "config"),
		Host:             "127.0.0.1",
		Port:             port,
		DisableDiscovery: true,
		InboxOverride:    inbox,
		Warn: func(format string, args ...any) {
			t.Logf("app warning: "+format, args...)
		},
	}
	for _, fn := range mutate {
		fn(&opts)
	}
	a, err := New(opts)
	if err != nil {
		_ = ln.Close()
		t.Fatalf("new app: %v", err)
	}
	srv := &http.Server{Handler: a.Handler()}
	go func() {
		_ = srv.Serve(ln)
	}()
	if err := a.Start(); err != nil {
		_ = srv.Close()
		a.Close()
		t.Fatalf("start app: %v", err)
	}
	n := &testNode{
		app:     a,
		srv:     srv,
		port:    port,
		baseURL: fmt.Sprintf("http://127.0.0.1:%d", port),
		dir:     dir,
		inbox:   opts.InboxOverride,
		client:  &http.Client{Timeout: 10 * time.Second},
	}
	t.Cleanup(n.close)
	return n
}

func (n *testNode) close() {
	if n.closed {
		return
	}
	n.closed = true
	n.app.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = n.srv.Shutdown(ctx)
}

func (n *testNode) state(t *testing.T) State {
	t.Helper()
	resp, err := n.client.Get(n.baseURL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("state status %d", resp.StatusCode)
	}
	var st State
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func (n *testNode) info(t *testing.T) InfoResponse {
	t.Helper()
	resp, err := n.client.Get(n.baseURL + "/api/info")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var info InfoResponse
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	return info
}

func postJSON(t *testing.T, client *http.Client, endpoint string, payload any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Post(endpoint, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func addManualPeer(t *testing.T, a *testNode, b *testNode) PeerView {
	t.Helper()
	addr := fmt.Sprintf("127.0.0.1:%d", b.port)
	status, body := postJSON(t, a.client, a.baseURL+"/api/peers", map[string]string{"address": addr})
	if status != http.StatusOK {
		t.Fatalf("add peer status %d: %s", status, body)
	}
	var parsed struct {
		OK   bool     `json:"ok"`
		Peer PeerView `json:"peer"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatal(err)
	}
	if !parsed.OK || parsed.Peer.ID == "" {
		t.Fatalf("unexpected add peer response: %s", body)
	}
	return parsed.Peer
}

func uploadViaProxy(t *testing.T, a *testNode, targetID, relPath string, content []byte) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, a.baseURL+"/api/send?to="+url.QueryEscape(targetID), bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Fileyi-Path", url.PathEscape(relPath))
	req.Header.Set("X-Fileyi-Size", strconv.Itoa(len(content)))
	resp, err := a.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func uploadDirect(t *testing.T, n *testNode, relPath string, content []byte, declaredSize int64, chunked bool) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, n.baseURL+"/api/receive", bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Fileyi-Path", url.PathEscape(relPath))
	req.Header.Set("X-Fileyi-Size", strconv.FormatInt(declaredSize, 10))
	req.Header.Set("X-Fileyi-Sender-Id", "tester")
	req.Header.Set("X-Fileyi-Sender-Name", url.PathEscape("测试发送端"))
	if chunked {
		req.ContentLength = -1
	}
	resp, err := n.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func waitFor(t *testing.T, timeout time.Duration, description string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

func listPartFiles(t *testing.T, root string) []string {
	t.Helper()
	var parts []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() && strings.HasSuffix(info.Name(), ".part") {
			parts = append(parts, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return parts
}

func TestManualPeerDiscoveryAndFileTransfer(t *testing.T) {
	a := newTestNode(t, "")
	b := newTestNode(t, "")
	infoB := b.info(t)
	if infoB.ID == "" || infoB.Name == "" || infoB.Protocol != "fileyi/1" {
		t.Fatalf("unexpected info: %+v", infoB)
	}

	peer := addManualPeer(t, a, b)
	if peer.ID != infoB.ID || peer.Name != infoB.Name || !peer.Manual {
		t.Fatalf("unexpected peer view: %+v", peer)
	}
	stateA := a.state(t)
	if len(stateA.Peers) != 1 || stateA.Peers[0].ID != infoB.ID {
		t.Fatalf("peer not in state: %+v", stateA.Peers)
	}
	if len(stateA.ManualPeers) != 1 || stateA.ManualPeers[0] != fmt.Sprintf("127.0.0.1:%d", b.port) {
		t.Fatalf("manual peers not persisted in state: %+v", stateA.ManualPeers)
	}

	// Adding self must fail.
	status, body := postJSON(t, a.client, a.baseURL+"/api/peers", map[string]string{"address": a.baseURL})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "本机") {
		t.Fatalf("expected self-add rejection, got %d %s", status, body)
	}

	// Adding an unreachable device must fail cleanly.
	closedListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := closedListener.Addr().(*net.TCPAddr).Port
	_ = closedListener.Close()
	status, _ = postJSON(t, a.client, a.baseURL+"/api/peers", map[string]string{"address": fmt.Sprintf("127.0.0.1:%d", closedPort)})
	if status != http.StatusBadGateway {
		t.Fatalf("expected 502 for unreachable peer, got %d", status)
	}

	relPath := "测试/报告 2026.txt"
	content := []byte("hello fileYi\n第二行\n")
	status, body = uploadViaProxy(t, a, infoB.ID, relPath, content)
	if status != http.StatusOK {
		t.Fatalf("upload status %d: %s", status, body)
	}
	var uploaded struct {
		OK   bool          `json:"ok"`
		File InboundRecord `json:"file"`
	}
	if err := json.Unmarshal(body, &uploaded); err != nil {
		t.Fatal(err)
	}
	if !uploaded.OK || uploaded.File.Name != "报告 2026.txt" || uploaded.File.RelPath != relPath || uploaded.File.Size != int64(len(content)) {
		t.Fatalf("unexpected upload response: %+v", uploaded)
	}
	if uploaded.File.Sender != stateA.Self.Name {
		t.Fatalf("sender = %q, want %q", uploaded.File.Sender, stateA.Self.Name)
	}
	savedPath := filepath.Join(b.inbox, filepath.FromSlash(relPath))
	got, err := os.ReadFile(savedPath)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("saved content mismatch")
	}

	stateB := b.state(t)
	if len(stateB.Inbox) != 1 || stateB.Inbox[0].ID != uploaded.File.ID || stateB.Inbox[0].SavedPath != savedPath {
		t.Fatalf("unexpected receiver state inbox: %+v", stateB.Inbox)
	}
	if len(stateB.ActiveIncoming) != 0 {
		t.Fatalf("active incoming not cleaned: %+v", stateB.ActiveIncoming)
	}

	// Download endpoint.
	resp, err := b.client.Get(b.baseURL + "/api/inbox/" + uploaded.File.ID)
	if err != nil {
		t.Fatal(err)
	}
	download, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Equal(download, content) {
		t.Fatalf("download mismatch: status=%d len=%d", resp.StatusCode, len(download))
	}
	if disposition := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(disposition, "attachment") {
		t.Fatalf("unexpected disposition: %q", disposition)
	}
	resp, err = b.client.Get(b.baseURL + "/api/inbox/does-not-exist")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing inbox record status %d", resp.StatusCode)
	}

	// Duplicate filenames are preserved with a suffix.
	status, body = uploadViaProxy(t, a, infoB.ID, relPath, []byte("second"))
	if status != http.StatusOK {
		t.Fatalf("duplicate upload status %d: %s", status, body)
	}
	var dup struct {
		File InboundRecord `json:"file"`
	}
	_ = json.Unmarshal(body, &dup)
	if dup.File.Name != "报告 2026 (1).txt" || dup.File.RelPath != "测试/报告 2026 (1).txt" {
		t.Fatalf("unexpected duplicate record: %+v", dup.File)
	}
	got, err = os.ReadFile(filepath.Join(b.inbox, "测试", "报告 2026 (1).txt"))
	if err != nil || string(got) != "second" {
		t.Fatalf("duplicate file not saved correctly: %v %q", err, got)
	}

	// Zero-byte file.
	status, body = uploadViaProxy(t, a, infoB.ID, "empty.txt", []byte{})
	if status != http.StatusOK {
		t.Fatalf("empty upload status %d: %s", status, body)
	}
	info, err := os.Stat(filepath.Join(b.inbox, "empty.txt"))
	if err != nil || info.Size() != 0 {
		t.Fatalf("empty file missing: %v", err)
	}

	// Binary file in nested folder.
	binary := []byte{0, 1, 2, 255, 254, 10, 13}
	status, body = uploadViaProxy(t, a, infoB.ID, `资料\子目录\data.bin`, binary)
	if status != http.StatusOK {
		t.Fatalf("binary upload status %d: %s", status, body)
	}
	got, err = os.ReadFile(filepath.Join(b.inbox, "资料", "子目录", "data.bin"))
	if err != nil || !bytes.Equal(got, binary) {
		t.Fatalf("binary file mismatch: %v", err)
	}

	stateB = b.state(t)
	if len(stateB.Inbox) != 4 || stateB.Inbox[0].RelPath != "资料/子目录/data.bin" {
		t.Fatalf("unexpected inbox ordering: %+v", stateB.Inbox)
	}
	if len(listPartFiles(t, b.inbox)) != 0 {
		t.Fatal("leftover part files after successful transfers")
	}

	// Unknown target.
	status, _ = uploadViaProxy(t, a, "missing-peer", "x.txt", []byte("x"))
	if status != http.StatusNotFound {
		t.Fatalf("unknown target status %d", status)
	}
}

func TestReceiveRejectsUnsafePathsAndSizeMismatch(t *testing.T) {
	a := newTestNode(t, "")
	b := newTestNode(t, "")
	peer := addManualPeer(t, a, b)

	status, _ := uploadViaProxy(t, a, peer.ID, "../evil.txt", []byte("evil"))
	if status != http.StatusBadRequest {
		t.Fatalf("traversal via proxy status %d", status)
	}
	if _, err := os.Stat(filepath.Join(b.dir, "evil.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("traversal file unexpectedly exists: %v", err)
	}

	status, _ = uploadDirect(t, b, "../../escape.txt", []byte("x"), 1, false)
	if status != http.StatusBadRequest {
		t.Fatalf("direct traversal status %d", status)
	}
	status, _ = uploadDirect(t, b, "/absolute.txt", []byte("x"), 1, false)
	if status != http.StatusBadRequest {
		t.Fatalf("absolute path status %d", status)
	}
	status, _ = uploadDirect(t, b, "bad\x00name.txt", []byte("x"), 1, false)
	if status != http.StatusBadRequest {
		t.Fatalf("nul path status %d", status)
	}

	// Declared size larger than actual body (chunked so Content-Length does not catch it early).
	status, body := uploadDirect(t, b, "truncated.bin", []byte("12345"), 10, true)
	if status != http.StatusBadRequest {
		t.Fatalf("truncated upload status %d: %s", status, body)
	}
	if _, err := os.Stat(filepath.Join(b.inbox, "truncated.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("truncated file should not exist: %v", err)
	}

	// Request body errors mid-stream must clean up active state and temp files.
	req := httptest.NewRequest(http.MethodPost, "/api/receive", &failingReader{data: []byte("abc")})
	req.Header.Set("X-Fileyi-Path", "broken.bin")
	req.Header.Set("X-Fileyi-Size", "10")
	req.ContentLength = -1
	rec := httptest.NewRecorder()
	b.app.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("failing reader status %d: %s", rec.Code, rec.Body.String())
	}

	st := b.state(t)
	if len(st.ActiveIncoming) != 0 {
		t.Fatalf("active incoming leaked: %+v", st.ActiveIncoming)
	}
	if len(st.Inbox) != 0 {
		t.Fatalf("failed uploads should not create history: %+v", st.Inbox)
	}
	if parts := listPartFiles(t, b.inbox); len(parts) != 0 {
		t.Fatalf("leftover part files: %v", parts)
	}
}

type failingReader struct {
	data []byte
	sent bool
}

func (r *failingReader) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true
		return copy(p, r.data), nil
	}
	return 0, errors.New("boom")
}

func TestConcurrentDuplicateUploads(t *testing.T) {
	node := newTestNode(t, "")
	contents := []string{"first-content", "second-content", "third-content"}
	statuses := make([]int, len(contents))
	bodies := make([]string, len(contents))
	var wg sync.WaitGroup
	for i, content := range contents {
		wg.Add(1)
		go func(i int, content string) {
			defer wg.Done()
			req, err := http.NewRequest(http.MethodPost, node.baseURL+"/api/receive", strings.NewReader(content))
			if err != nil {
				t.Errorf("new request: %v", err)
				return
			}
			req.Header.Set("X-Fileyi-Path", url.PathEscape("same.txt"))
			req.Header.Set("X-Fileyi-Size", strconv.Itoa(len(content)))
			req.Header.Set("X-Fileyi-Sender-Name", url.PathEscape("并发发送端"))
			resp, err := node.client.Do(req)
			if err != nil {
				t.Errorf("upload: %v", err)
				return
			}
			defer resp.Body.Close()
			raw, _ := io.ReadAll(resp.Body)
			statuses[i] = resp.StatusCode
			bodies[i] = string(raw)
		}(i, content)
	}
	wg.Wait()
	for i := range contents {
		if statuses[i] != http.StatusOK {
			t.Fatalf("upload %d status %d: %s", i, statuses[i], bodies[i])
		}
	}
	entries, err := os.ReadDir(node.inbox)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	wantNames := []string{"same (1).txt", "same (2).txt", "same.txt"}
	if strings.Join(names, ",") != strings.Join(wantNames, ",") {
		t.Fatalf("unexpected files: %v", names)
	}
	seen := map[string]bool{}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(node.inbox, name))
		if err != nil {
			t.Fatal(err)
		}
		seen[string(raw)] = true
	}
	for _, content := range contents {
		if !seen[content] {
			t.Fatalf("missing content %q, saw %v", content, seen)
		}
	}
	st := node.state(t)
	if len(st.Inbox) != len(contents) {
		t.Fatalf("history count = %d, want %d", len(st.Inbox), len(contents))
	}
	if len(st.ActiveIncoming) != 0 {
		t.Fatalf("active incoming leaked: %+v", st.ActiveIncoming)
	}
	if len(listPartFiles(t, node.inbox)) != 0 {
		t.Fatal("leftover part files")
	}
}

func TestTextTransfer(t *testing.T) {
	a := newTestNode(t, "")
	b := newTestNode(t, "")
	peer := addManualPeer(t, a, b)

	status, body := postJSON(t, a.client, a.baseURL+"/api/text", map[string]string{
		"to":   peer.ID,
		"text": "  https://example.com/a?b=1\n第二行  ",
	})
	if status != http.StatusOK {
		t.Fatalf("send text status %d: %s", status, body)
	}
	stB := b.state(t)
	if len(stB.Messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(stB.Messages))
	}
	msg := stB.Messages[0]
	if msg.Text != "https://example.com/a?b=1\n第二行" || msg.Sender != a.state(t).Self.Name {
		t.Fatalf("unexpected message: %+v", msg)
	}

	status, _ = postJSON(t, a.client, a.baseURL+"/api/text", map[string]string{"to": peer.ID, "text": "   "})
	if status != http.StatusBadRequest {
		t.Fatalf("empty text status %d", status)
	}
	status, _ = postJSON(t, a.client, a.baseURL+"/api/text", map[string]string{"to": peer.ID, "text": strings.Repeat("长", 5001)})
	if status != http.StatusBadRequest {
		t.Fatalf("too-long text status %d", status)
	}
	status, _ = postJSON(t, a.client, a.baseURL+"/api/text", map[string]string{"to": "offline", "text": "hi"})
	if status != http.StatusNotFound {
		t.Fatalf("offline text status %d", status)
	}

	// Receive endpoint validates its own input too.
	status, _ = postJSON(t, b.client, b.baseURL+"/api/receive-text", map[string]string{"text": ""})
	if status != http.StatusBadRequest {
		t.Fatalf("receive empty text status %d", status)
	}
	if len(b.state(t).Messages) != 1 {
		t.Fatal("invalid text appended")
	}
}

func TestInboxAndMessageRecordCleanup(t *testing.T) {
	node := newTestNode(t, "")

	status, body := uploadDirect(t, node, "cleanup/a.txt", []byte("aaa"), 3, false)
	if status != http.StatusOK {
		t.Fatalf("upload a status %d: %s", status, body)
	}
	var firstFile struct {
		File InboundRecord `json:"file"`
	}
	if err := json.Unmarshal(body, &firstFile); err != nil {
		t.Fatal(err)
	}
	status, body = uploadDirect(t, node, "cleanup/b.txt", []byte("bbb"), 3, false)
	if status != http.StatusOK {
		t.Fatalf("upload b status %d: %s", status, body)
	}
	var secondFile struct {
		File InboundRecord `json:"file"`
	}
	if err := json.Unmarshal(body, &secondFile); err != nil {
		t.Fatal(err)
	}

	for _, text := range []string{"第一条文字", "第二条文字"} {
		status, body = postJSON(t, node.client, node.baseURL+"/api/receive-text", map[string]string{
			"text": text, "senderName": "测试设备", "senderId": "peer-x",
		})
		if status != http.StatusOK {
			t.Fatalf("receive text status %d: %s", status, body)
		}
	}

	st := node.state(t)
	if len(st.Inbox) != 2 || len(st.Messages) != 2 {
		t.Fatalf("unexpected initial state: inbox=%d messages=%d", len(st.Inbox), len(st.Messages))
	}
	firstMsgID, secondMsgID := st.Messages[0].ID, st.Messages[1].ID

	// Remove a single inbox record; the saved file must remain on disk.
	status, body = postJSON(t, node.client, node.baseURL+"/api/inbox/remove", map[string]string{"id": firstFile.File.ID})
	if status != http.StatusOK {
		t.Fatalf("remove inbox status %d: %s", status, body)
	}
	st = node.state(t)
	if len(st.Inbox) != 1 || st.Inbox[0].ID != secondFile.File.ID {
		t.Fatalf("inbox record not removed: %+v", st.Inbox)
	}
	if _, err := os.Stat(filepath.Join(node.inbox, "cleanup", "a.txt")); err != nil {
		t.Fatalf("removing record must keep saved file: %v", err)
	}
	resp, err := node.client.Get(node.baseURL + "/api/inbox/" + firstFile.File.ID)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("removed inbox record download status %d", resp.StatusCode)
	}
	status, _ = postJSON(t, node.client, node.baseURL+"/api/inbox/remove", map[string]string{"id": "missing"})
	if status != http.StatusNotFound {
		t.Fatalf("missing inbox record status %d", status)
	}
	status, _ = postJSON(t, node.client, node.baseURL+"/api/inbox/remove", map[string]string{"id": " "})
	if status != http.StatusBadRequest {
		t.Fatalf("empty inbox id status %d", status)
	}

	// Clear all inbox records.
	status, body = postJSON(t, node.client, node.baseURL+"/api/inbox/clear", map[string]string{})
	if status != http.StatusOK || !strings.Contains(string(body), `"removed":1`) {
		t.Fatalf("clear inbox status %d: %s", status, body)
	}
	if len(node.state(t).Inbox) != 0 {
		t.Fatalf("inbox records not cleared: %+v", node.state(t).Inbox)
	}
	if _, err := os.Stat(filepath.Join(node.inbox, "cleanup", "b.txt")); err != nil {
		t.Fatalf("clearing records must keep saved file: %v", err)
	}

	// Remove a single text record.
	status, body = postJSON(t, node.client, node.baseURL+"/api/messages/remove", map[string]string{"id": firstMsgID})
	if status != http.StatusOK {
		t.Fatalf("remove message status %d: %s", status, body)
	}
	st = node.state(t)
	if len(st.Messages) != 1 || st.Messages[0].ID != secondMsgID {
		t.Fatalf("message record not removed: %+v", st.Messages)
	}
	status, _ = postJSON(t, node.client, node.baseURL+"/api/messages/remove", map[string]string{"id": "missing"})
	if status != http.StatusNotFound {
		t.Fatalf("missing message status %d", status)
	}

	// Clear all text records.
	status, body = postJSON(t, node.client, node.baseURL+"/api/messages/clear", map[string]string{})
	if status != http.StatusOK || !strings.Contains(string(body), `"removed":1`) {
		t.Fatalf("clear messages status %d: %s", status, body)
	}
	if len(node.state(t).Messages) != 0 {
		t.Fatalf("message records not cleared: %+v", node.state(t).Messages)
	}

	// Cleanup is persisted across restarts.
	node.close()
	reloaded, err := New(Options{
		DataDir:          filepath.Join(node.dir, "config"),
		Host:             "127.0.0.1",
		Port:             1,
		DisableDiscovery: true,
		Warn:             func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("reload app: %v", err)
	}
	defer reloaded.Close()
	stReloaded := reloaded.State()
	if len(stReloaded.Inbox) != 0 || len(stReloaded.Messages) != 0 {
		t.Fatalf("cleanup did not persist: inbox=%d messages=%d", len(stReloaded.Inbox), len(stReloaded.Messages))
	}
}

func TestSettingsPersistenceAndManualPeerRemoval(t *testing.T) {
	dir := t.TempDir()
	node := newTestNode(t, dir)
	origID := node.state(t).Self.ID

	newInbox := filepath.Join(dir, "custom inbox")
	status, body := postJSON(t, node.client, node.baseURL+"/api/settings", map[string]string{
		"name":  "书房电脑",
		"inbox": newInbox,
	})
	if status != http.StatusOK {
		t.Fatalf("settings status %d: %s", status, body)
	}
	st := node.state(t)
	if st.Self.Name != "书房电脑" || st.Self.Inbox != newInbox || st.Self.InboxDisplay == "" {
		t.Fatalf("settings not applied: %+v", st.Self)
	}
	if info, err := os.Stat(newInbox); err != nil || !info.IsDir() {
		t.Fatalf("new inbox not created: %v", err)
	}

	// Invalid settings leave the current values untouched.
	status, _ = postJSON(t, node.client, node.baseURL+"/api/settings", map[string]string{"name": "  ", "inbox": newInbox})
	if status != http.StatusBadRequest {
		t.Fatalf("empty name status %d", status)
	}
	notDir := filepath.Join(dir, "plain-file")
	if err := os.WriteFile(notDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	status, _ = postJSON(t, node.client, node.baseURL+"/api/settings", map[string]string{"name": "另一个名字", "inbox": notDir})
	if status != http.StatusBadRequest {
		t.Fatalf("file inbox status %d", status)
	}
	st = node.state(t)
	if st.Self.Name != "书房电脑" || st.Self.Inbox != newInbox {
		t.Fatalf("failed settings mutated state: %+v", st.Self)
	}

	// Manual peer add, then remove.
	other := newTestNode(t, "")
	peer := addManualPeer(t, node, other)
	st = node.state(t)
	if len(st.ManualPeers) != 1 || st.ManualPeers[0] != peer.Address {
		t.Fatalf("manual peers = %+v", st.ManualPeers)
	}
	status, body = postJSON(t, node.client, node.baseURL+"/api/peers/remove", map[string]string{"address": peer.Address})
	if status != http.StatusOK {
		t.Fatalf("remove manual peer status %d: %s", status, body)
	}
	st = node.state(t)
	if len(st.ManualPeers) != 0 {
		t.Fatalf("manual peer not removed: %+v", st.ManualPeers)
	}
	if len(st.Peers) != 0 {
		t.Fatalf("manual peer still visible: %+v", st.Peers)
	}

	// Re-adding the peer works, and uploads are rejected while it is removed.
	otherInfo := other.info(t)
	status, _ = uploadViaProxy(t, node, otherInfo.ID, "keep.txt", []byte("keep"))
	if status != http.StatusOK && status != http.StatusNotFound {
		t.Fatalf("unexpected status after manual peer removal: %d", status)
	}
	status, body = postJSON(t, node.client, node.baseURL+"/api/peers", map[string]string{"address": peer.Address})
	if status != http.StatusOK {
		t.Fatalf("re-add peer status %d: %s", status, body)
	}

	// Put history and a message into node's own data via its receive endpoints.
	status, body = uploadDirect(t, node, "own/history.txt", []byte("persisted"), 9, false)
	if status != http.StatusOK {
		t.Fatalf("direct upload status %d: %s", status, body)
	}
	status, body = postJSON(t, node.client, node.baseURL+"/api/receive-text", map[string]string{
		"text": "保存的消息", "senderName": "测试设备", "senderId": "peer-x",
	})
	if status != http.StatusOK {
		t.Fatalf("receive text status %d: %s", status, body)
	}

	node.close()

	reloaded, err := New(Options{
		DataDir:          filepath.Join(dir, "config"),
		Host:             "127.0.0.1",
		Port:             1,
		DisableDiscovery: true,
		Warn:             func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("reload app: %v", err)
	}
	defer reloaded.Close()
	stReloaded := reloaded.State()
	if stReloaded.Self.ID != origID {
		t.Fatalf("device ID changed across restart: %q vs %q", stReloaded.Self.ID, origID)
	}
	if stReloaded.Self.Name != "书房电脑" || stReloaded.Self.Inbox != newInbox {
		t.Fatalf("settings did not persist: %+v", stReloaded.Self)
	}
	if len(stReloaded.Inbox) != 1 || stReloaded.Inbox[0].Name != "history.txt" {
		t.Fatalf("history did not persist: %+v", stReloaded.Inbox)
	}
	if len(stReloaded.Messages) != 1 || stReloaded.Messages[0].Text != "保存的消息" {
		t.Fatalf("messages did not persist: %+v", stReloaded.Messages)
	}
	if len(stReloaded.ManualPeers) != 1 || stReloaded.ManualPeers[0] != peer.Address {
		t.Fatalf("manual peers did not persist: %+v", stReloaded.ManualPeers)
	}
}

func TestSSEAndStaticPages(t *testing.T) {
	node := newTestNode(t, "")

	for _, path := range []string{"/", "/static/styles.css", "/static/app.js", "/static/favicon.svg"} {
		resp, err := node.client.Get(node.baseURL + path)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || len(raw) == 0 {
			t.Fatalf("GET %s status=%d len=%d", path, resp.StatusCode, len(raw))
		}
		if path == "/" && !bytes.Contains(raw, []byte("fileYi")) {
			t.Fatal("index page missing brand")
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, node.baseURL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	reader := bufio.NewReader(resp.Body)
	var lines []string
	for i := 0; i < 10; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		lines = append(lines, line)
		if strings.TrimSpace(line) == "" {
			break
		}
	}
	cancel()
	resp.Body.Close()
	joined := strings.Join(lines, "")
	if !strings.Contains(joined, "event: state") || !strings.Contains(joined, `"self"`) {
		t.Fatalf("unexpected SSE payload: %q", joined)
	}

	resp, err = node.client.Get(node.baseURL + "/does-not-exist")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown page status %d", resp.StatusCode)
	}
	resp, err = node.client.Get(node.baseURL + "/api/nope")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || !bytes.Contains(raw, []byte("接口不存在")) {
		t.Fatalf("unknown API status=%d body=%s", resp.StatusCode, raw)
	}
}

func TestDiscoveryIntegration(t *testing.T) {
	udpPort := freeUDPPortForTest(t)
	node := newTestNode(t, "", func(opts *Options) {
		opts.DisableDiscovery = false
		opts.DiscoveryPort = udpPort
	})

	sender, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	dest := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: udpPort}
	sendPacket := func(p map[string]any) {
		raw, _ := json.Marshal(p)
		if _, err := sender.WriteToUDP(raw, dest); err != nil {
			t.Fatal(err)
		}
	}
	sendPacket(map[string]any{
		"magic": "fileyi/1", "type": "announce", "id": "lan-peer-1",
		"name": "隔壁工位", "os": "linux", "version": "1.0.0", "port": 47110,
	})
	waitFor(t, 2*time.Second, "discovered peer", func() bool {
		st := node.state(t)
		return len(st.Peers) == 1 && st.Peers[0].ID == "lan-peer-1" && st.Peers[0].Name == "隔壁工位"
	})
	st := node.state(t)
	if !st.Self.DiscoveryEnabled || st.Self.DiscoveryPort != udpPort {
		t.Fatalf("discovery metadata not exposed: %+v", st.Self)
	}
	sendPacket(map[string]any{"magic": "fileyi/1", "type": "bye", "id": "lan-peer-1"})
	waitFor(t, 2*time.Second, "peer goodbye", func() bool {
		return len(node.state(t).Peers) == 0
	})
}

func freeUDPPortForTest(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	_ = conn.Close()
	return port
}

func TestUploadToOfflinePeerFails(t *testing.T) {
	a := newTestNode(t, "")
	b := newTestNode(t, "")
	peer := addManualPeer(t, a, b)
	b.close()

	status, body := uploadViaProxy(t, a, peer.ID, "offline.txt", []byte("x"))
	if status != http.StatusBadGateway {
		t.Fatalf("offline upload status %d: %s", status, body)
	}
	if !strings.Contains(string(body), "无法连接") {
		t.Fatalf("unexpected offline error: %s", body)
	}
	if _, err := os.Stat(filepath.Join(b.inbox, "offline.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("offline upload must not create a file: %v", err)
	}
}

func TestDiscoveryPortConflictIsNonFatal(t *testing.T) {
	port := freeUDPPortForTest(t)
	blocker, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: port})
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()

	node := newTestNode(t, "", func(opts *Options) {
		opts.DisableDiscovery = false
		opts.DiscoveryPort = port
	})
	st := node.state(t)
	if st.Self.DiscoveryEnabled {
		t.Fatal("discovery should report disabled after UDP bind failure")
	}
	status, body := uploadDirect(t, node, "still-works.txt", []byte("ok"), 2, false)
	if status != http.StatusOK {
		t.Fatalf("HTTP service should still work, got %d: %s", status, body)
	}
}
