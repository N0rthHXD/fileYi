package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func randomID(bytes int) string {
	if bytes <= 0 {
		bytes = 16
	}
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", os.Getpid())
	}
	return hex.EncodeToString(buf)
}

func defaultInbox() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", "fileYi-inbox")
	}
	downloads := filepath.Join(home, "Downloads")
	if runtime.GOOS == "linux" {
		if dir := xdgDownloadDir(home); dir != "" {
			downloads = dir
		}
	}
	return filepath.Join(downloads, "fileYi")
}

func xdgDownloadDir(home string) string {
	raw, err := os.ReadFile(filepath.Join(home, ".config", "user-dirs.dirs"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "XDG_DOWNLOAD_DIR=") {
			continue
		}
		val := strings.TrimPrefix(line, "XDG_DOWNLOAD_DIR=")
		val = strings.Trim(val, `"'`)
		val = strings.ReplaceAll(val, "$HOME", home)
		if filepath.IsAbs(val) && filepath.Clean(val) != filepath.Clean(home) {
			return filepath.Clean(val)
		}
	}
	return ""
}

func expandPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", errors.New("路径不能为空")
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", errors.New("无法定位用户主目录")
		}
		p = filepath.Join(home, p[1:])
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", errors.New("路径无效")
	}
	return filepath.Clean(abs), nil
}

func prepareInbox(raw string) (string, error) {
	dir, err := expandPath(raw)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("无法创建文件夹: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", errors.New("该路径不是文件夹")
	}
	probe, err := os.CreateTemp(dir, ".fileyi-write-check-*")
	if err != nil {
		return "", fmt.Errorf("文件夹不可写: %w", err)
	}
	probeName := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probeName)
	return dir, nil
}

func compactHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	home = filepath.Clean(home)
	clean := filepath.Clean(path)
	if clean == home {
		return "~"
	}
	prefix := home + string(filepath.Separator)
	if strings.HasPrefix(clean, prefix) {
		return "~" + string(filepath.Separator) + strings.TrimPrefix(clean, prefix)
	}
	return clean
}

func validateDeviceName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errors.New("设备名称不能为空")
	}
	if !utf8.ValidString(name) {
		return "", errors.New("设备名称包含非法字符")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errors.New("设备名称不能包含控制字符")
		}
	}
	if utf8.RuneCountInString(name) > 32 {
		return "", errors.New("设备名称最多 32 个字符")
	}
	return name, nil
}

func sanitizeRemoteName(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if !utf8.ValidString(s) || s == "" {
		return fallback
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	s = strings.TrimSpace(b.String())
	if s == "" {
		return fallback
	}
	if r := []rune(s); len(r) > 64 {
		s = string(r[:64])
	}
	return s
}

func sanitizeShort(raw string, max int) string {
	s := strings.TrimSpace(raw)
	if !utf8.ValidString(s) {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	s = strings.TrimSpace(b.String())
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

func sanitizeToken(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
			if b.Len() >= 64 {
				break
			}
		}
	}
	return b.String()
}

func sanitizeRelPath(raw string) (string, error) {
	if raw == "" || !utf8.ValidString(raw) {
		return "", errors.New("文件路径无效")
	}
	normalized := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return "", errors.New("文件路径不能是绝对路径")
	}
	if strings.ContainsRune(normalized, '\x00') {
		return "", errors.New("文件路径包含非法字符")
	}
	parts := strings.Split(normalized, "/")
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return "", errors.New("文件路径不能包含上级目录")
		}
		if filepath.IsAbs(part) || filepath.VolumeName(part) != "" {
			return "", errors.New("文件路径无效")
		}
		if runtime.GOOS == "windows" {
			part = strings.TrimRight(part, " .")
			if part == "" || strings.ContainsAny(part, `<>:"|?*`) {
				return "", errors.New("文件名包含非法字符")
			}
			if isWindowsReserved(part) {
				part = "_" + part
			}
		}
		part = truncateComponent(part, 200)
		clean = append(clean, part)
	}
	if len(clean) == 0 {
		return "", errors.New("文件路径无效")
	}
	if len(clean) > 32 {
		return "", errors.New("文件夹层级过深")
	}
	return filepath.Join(clean...), nil
}

func isWindowsReserved(name string) bool {
	upper := strings.ToUpper(name)
	if i := strings.IndexByte(upper, '.'); i >= 0 {
		upper = upper[:i]
	}
	switch upper {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	for _, prefix := range []string{"COM", "LPT"} {
		if len(upper) == 4 && strings.HasPrefix(upper, prefix) && upper[3] >= '1' && upper[3] <= '9' {
			return true
		}
	}
	return false
}

func truncateUTF8Bytes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	cut := 0
	for i := range s {
		if i > max {
			break
		}
		cut = i
	}
	if cut == 0 {
		return ""
	}
	return s[:cut]
}

func truncateComponent(name string, max int) string {
	if len(name) <= max {
		return name
	}
	base, ext := splitNameExt(name)
	base = truncateUTF8Bytes(base, max-len(ext))
	if base == "" {
		base = "file"
	}
	return base + ext
}

func splitNameExt(name string) (string, string) {
	if i := strings.LastIndex(name, "."); i > 0 {
		ext := name[i:]
		if len(ext) <= 32 {
			return name[:i], ext
		}
	}
	return name, ""
}

func uniqueDestination(dir, name string, reserved map[string]struct{}) string {
	candidate := filepath.Join(dir, name)
	if !pathTaken(candidate, reserved) {
		return candidate
	}
	base, ext := splitNameExt(name)
	for i := 1; ; i++ {
		suffix := fmt.Sprintf(" (%d)", i)
		trimmed := truncateUTF8Bytes(base, 255-len(ext)-len(suffix))
		if trimmed == "" {
			trimmed = "file"
		}
		candidate = filepath.Join(dir, trimmed+suffix+ext)
		if !pathTaken(candidate, reserved) {
			return candidate
		}
	}
}

func pathTaken(path string, reserved map[string]struct{}) bool {
	if _, ok := reserved[path]; ok {
		return true
	}
	_, err := os.Lstat(path)
	return err == nil
}

func normalizePeerAddress(raw string, defaultPort int) (string, string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", errors.New("请输入设备地址")
	}
	if strings.Contains(s, "://") {
		if !strings.HasPrefix(strings.ToLower(s), "http://") {
			return "", "", errors.New("仅支持 IP 或 IP:端口 格式")
		}
	} else {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", "", errors.New("地址格式无效，请输入如 192.168.1.20 或 192.168.1.20:47110")
	}
	host := u.Hostname()
	if host == "" || strings.ContainsAny(host, " \t\r\n") {
		return "", "", errors.New("地址格式无效，请输入如 192.168.1.20 或 192.168.1.20:47110")
	}
	portStr := u.Port()
	if portStr == "" {
		portStr = strconv.Itoa(defaultPort)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", "", errors.New("端口无效")
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	return addr, "http://" + addr, nil
}

func splitHostPort(addr string) (string, int) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return addr, 0
	}
	port, _ := strconv.Atoi(portStr)
	return host, port
}
