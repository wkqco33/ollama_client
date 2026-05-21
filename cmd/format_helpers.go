package cmd

import (
	"encoding/json"
	"os"

	"ollama_client/internal/apperrors"
)

// parseFormatFlags는 --format 및 --schema 플래그 값을 파싱하여 Ollama API가 요구하는 형식(format 필드용)으로 변환합니다.
// schemaPath가 지정되면 스키마 파일을 로드하여 JSON 객체(map[string]any)로 반환하며,
// format이 "json"이면 "json" 문자열을 반환합니다.
func parseFormatFlags(format string, schemaPath string) (any, error) {
	if schemaPath != "" {
		data, err := os.ReadFile(schemaPath)
		if err != nil {
			return nil, apperrors.New(apperrors.KindIO, "cmd.parseFormatFlags", "스키마 파일을 읽지 못했습니다: "+schemaPath, err)
		}

		var schema map[string]any
		if err := json.Unmarshal(data, &schema); err != nil {
			return nil, apperrors.New(apperrors.KindUsage, "cmd.parseFormatFlags", "올바르지 않은 JSON 스키마 형식입니다", err)
		}
		return schema, nil
	}

	if format == "json" {
		return "json", nil
	}

	return nil, nil
}
