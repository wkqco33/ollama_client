package media

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestIsPDF(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"doc.pdf", true},
		{"DOC.PDF", true},
		{"doc.txt", false},
		{"file.pdfx", false},
	}
	for _, c := range cases {
		if got := IsPDF(c.path); got != c.want {
			t.Errorf("IsPDF(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestIsImage(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"photo.jpg", true},
		{"photo.JPEG", true},
		{"image.PNG", true},
		{"anim.gif", true},
		{"doc.pdf", false},
		{"file.txt", false},
	}
	for _, c := range cases {
		if got := IsImage(c.path); got != c.want {
			t.Errorf("IsImage(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestDetectFileKind(t *testing.T) {
	cases := []struct{ path, want string }{
		{"report.pdf", "pdf"},
		{"photo.jpg", "image"},
		{"image.webp", "image"},
		{"code.go", "text"},
		{"README.md", "text"},
	}
	for _, c := range cases {
		if got := DetectFileKind(c.path); got != c.want {
			t.Errorf("DetectFileKind(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

func TestEncodeImageBase64(t *testing.T) {
	// 임시 파일 생성
	content := []byte("fake image data 12345")
	tmp, err := os.CreateTemp(t.TempDir(), "img*.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tmp.Write(content); err != nil {
		t.Fatal(err)
	}
	tmp.Close()

	b64, err := EncodeImageBase64(tmp.Name())
	if err != nil {
		t.Fatalf("EncodeImageBase64 error: %v", err)
	}

	decoded, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatalf("base64 decode error: %v", err)
	}
	if string(decoded) != string(content) {
		t.Errorf("decoded content mismatch: got %q, want %q", decoded, content)
	}
}

func TestEncodeImageBase64_FileNotFound(t *testing.T) {
	_, err := EncodeImageBase64(filepath.Join(t.TempDir(), "nonexistent.jpg"))
	if err == nil {
		t.Error("expected error for nonexistent file, got nil")
	}
}
