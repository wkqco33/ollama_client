package media

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const maxImageBytes = 10 * 1024 * 1024 // 10MB

var imageExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".gif":  true,
	".webp": true,
	".bmp":  true,
	".tiff": true,
	".tif":  true,
}

func IsPDF(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".pdf")
}

func IsImage(path string) bool {
	return imageExts[strings.ToLower(filepath.Ext(path))]
}

// DetectFileKind returns "pdf", "image", or "text".
func DetectFileKind(path string) string {
	switch {
	case IsPDF(path):
		return "pdf"
	case IsImage(path):
		return "image"
	default:
		return "text"
	}
}

// ExtractPDFText extracts text from a PDF file using pdftotext (poppler-utils).
func ExtractPDFText(ctx context.Context, path string) (string, error) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		return "", fmt.Errorf("pdftotext가 설치되지 않았습니다. 설치 방법: apt install poppler-utils 또는 brew install poppler")
	}

	// "-" as output means stdout
	out, err := exec.CommandContext(ctx, "pdftotext", "-layout", "-enc", "UTF-8", path, "-").Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("PDF 텍스트 추출 타임아웃: %w", ctx.Err())
		}
		return "", fmt.Errorf("pdftotext 실행 실패: %w", err)
	}

	text := strings.TrimSpace(string(out))
	if text == "" {
		return "", fmt.Errorf("PDF에서 텍스트를 추출하지 못했습니다. 스캔된 PDF는 OCR이 필요합니다")
	}
	return text, nil
}

// EncodeImageBase64 reads an image file and returns its base64-encoded content.
func EncodeImageBase64(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("파일 상태를 읽지 못했습니다: %w", err)
	}
	if info.Size() > maxImageBytes {
		return "", fmt.Errorf("이미지 파일이 너무 큽니다 (최대 10MB, 현재 %d bytes)", info.Size())
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("이미지 파일을 읽지 못했습니다: %w", err)
	}
	return base64.StdEncoding.EncodeToString(data), nil
}
