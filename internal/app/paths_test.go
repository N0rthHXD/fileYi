package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSanitizeRelPath(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "simple", input: "report.pdf", want: "report.pdf"},
		{name: "folder", input: "photos/2026/a.jpg", want: filepath.Join("photos", "2026", "a.jpg")},
		{name: "backslashes", input: `docs\notes\a.txt`, want: filepath.Join("docs", "notes", "a.txt")},
		{name: "dot segments", input: "a/./b//c.txt", want: filepath.Join("a", "b", "c.txt")},
		{name: "unicode", input: "资料/测试 文件.txt", want: filepath.Join("资料", "测试 文件.txt")},
		{name: "traversal", input: "../evil.txt", wantErr: true},
		{name: "nested traversal", input: "a/../../evil.txt", wantErr: true},
		{name: "windows traversal", input: `a\..\..\evil.txt`, wantErr: true},
		{name: "absolute", input: "/etc/passwd", wantErr: true},
		{name: "empty", input: "", wantErr: true},
		{name: "only dots", input: "././", wantErr: true},
		{name: "nul byte", input: "a\x00b.txt", wantErr: true},
		{name: "too deep", input: strings.Repeat("a/", 33) + "b.txt", wantErr: true},
		{name: "long component", input: strings.Repeat("a", 320) + ".txt", want: strings.Repeat("a", 196) + ".txt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := sanitizeRelPath(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
			if len(filepath.Base(got)) > 255 {
				t.Fatalf("component too long: %d", len(filepath.Base(got)))
			}
		})
	}
}

func TestUniqueDestination(t *testing.T) {
	dir := t.TempDir()
	reserved := map[string]struct{}{}

	first := uniqueDestination(dir, "report.pdf", reserved)
	if first != filepath.Join(dir, "report.pdf") {
		t.Fatalf("unexpected first path: %s", first)
	}
	reserved[first] = struct{}{}

	second := uniqueDestination(dir, "report.pdf", reserved)
	if second != filepath.Join(dir, "report (1).pdf") {
		t.Fatalf("unexpected second path: %s", second)
	}
	reserved[second] = struct{}{}

	if err := os.WriteFile(filepath.Join(dir, "report (2).pdf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	third := uniqueDestination(dir, "report.pdf", reserved)
	if third != filepath.Join(dir, "report (3).pdf") {
		t.Fatalf("unexpected third path: %s", third)
	}

	dotfile := uniqueDestination(dir, ".env", reserved)
	if dotfile != filepath.Join(dir, ".env") {
		t.Fatalf("unexpected dotfile path: %s", dotfile)
	}
	reserved[dotfile] = struct{}{}
	dotfile2 := uniqueDestination(dir, ".env", reserved)
	if dotfile2 != filepath.Join(dir, ".env (1)") {
		t.Fatalf("unexpected dotfile duplicate path: %s", dotfile2)
	}

	longName := strings.Repeat("q", 250) + ".txt"
	candidate := uniqueDestination(dir, longName, map[string]struct{}{filepath.Join(dir, longName): {}})
	if _, err := os.Lstat(candidate); err == nil {
		t.Fatal("unexpected existing candidate")
	}
	if len(filepath.Base(candidate)) > 255 {
		t.Fatalf("candidate too long: %d", len(filepath.Base(candidate)))
	}
	if !strings.HasSuffix(candidate, " (1).txt") {
		t.Fatalf("unexpected candidate suffix: %s", candidate)
	}
}

func TestNormalizePeerAddress(t *testing.T) {
	tests := []struct {
		input     string
		wantAddr  string
		wantURL   string
		wantError bool
	}{
		{input: "192.168.1.20", wantAddr: "192.168.1.20:47110", wantURL: "http://192.168.1.20:47110"},
		{input: "192.168.1.20:9000", wantAddr: "192.168.1.20:9000", wantURL: "http://192.168.1.20:9000"},
		{input: "http://192.168.1.20:9000/", wantAddr: "192.168.1.20:9000", wantURL: "http://192.168.1.20:9000"},
		{input: "  my-pc.local  ", wantAddr: "my-pc.local:47110", wantURL: "http://my-pc.local:47110"},
		{input: "https://192.168.1.20", wantError: true},
		{input: "192.168.1.20:99999", wantError: true},
		{input: "192.168.1.20/path", wantError: true},
		{input: "", wantError: true},
	}
	for _, tt := range tests {
		addr, baseURL, err := normalizePeerAddress(tt.input, 47110)
		if tt.wantError {
			if err == nil {
				t.Fatalf("%q: expected error, got %q %q", tt.input, addr, baseURL)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", tt.input, err)
		}
		if addr != tt.wantAddr || baseURL != tt.wantURL {
			t.Fatalf("%q: got %q %q, want %q %q", tt.input, addr, baseURL, tt.wantAddr, tt.wantURL)
		}
	}
}

func TestValidateDeviceName(t *testing.T) {
	if name, err := validateDeviceName("  办公电脑  "); err != nil || name != "办公电脑" {
		t.Fatalf("got %q, %v", name, err)
	}
	if _, err := validateDeviceName("   "); err == nil {
		t.Fatal("expected error for empty name")
	}
	if _, err := validateDeviceName("a\nb"); err == nil {
		t.Fatal("expected error for control character")
	}
	if _, err := validateDeviceName(strings.Repeat("字", 33)); err == nil {
		t.Fatal("expected error for long name")
	}
}

func TestPrepareInboxRejectsFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareInbox(file); err == nil {
		t.Fatal("expected error when inbox path is a file")
	}
	good, err := prepareInbox(filepath.Join(dir, "nested", "inbox"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info, err := os.Stat(good); err != nil || !info.IsDir() {
		t.Fatalf("inbox not created: %v", err)
	}
}

func TestWindowsReservedName(t *testing.T) {
	if runtime.GOOS != "windows" {
		if !isWindowsReserved("CON.txt") || !isWindowsReserved("com1") || isWindowsReserved("console.txt") {
			t.Fatal("unexpected windows reserved name detection")
		}
	}
}
