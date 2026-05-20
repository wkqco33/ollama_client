package summarizer

import (
	"fmt"
	"strings"

	"ollama_client/internal/tools"
)

func Summarize(toolName string, result tools.Result) string {
	content := strings.TrimSpace(result.Content)
	if content == "" {
		return ""
	}
	switch toolName {
	case "file_read":
		return summarizeFileRead(result)
	case "file_edit":
		return content // 성공 메시지가 짧으므로 그대로 반환
	case "file_find":
		return summarizeFind(result)
	case "grep_search":
		return summarizeGrep(result)
	case "shell_run":
		return summarizeHeadTail("shell output", content, 8, 4)
	case "http_fetch":
		return summarizeHeadTail("http response", content, 12, 0)
	default:
		return summarizeHeadTail(toolName, content, 10, 4)
	}
}

func summarizeFileRead(result tools.Result) string {
	content := strings.TrimSpace(result.Content)
	lines := strings.Split(content, "\n")
	const maxLines = 60
	if len(lines) <= maxLines+5 {
		prefix := "file content"
		if path, ok := result.Meta["path"].(string); ok && path != "" {
			prefix = fmt.Sprintf("file %s", path)
		}
		return prefix + ":\n" + content
	}

	shown := lines[:maxLines]
	prefix := "file snippet"
	if path, ok := result.Meta["path"].(string); ok && path != "" {
		prefix = fmt.Sprintf("file %s", path)
	}
	return prefix + ":\n" + strings.Join(shown, "\n") + suffixIfTrimmed(content, shown)
}

func summarizeFind(result tools.Result) string {
	content := strings.TrimSpace(result.Content)
	lines := strings.Split(content, "\n")
	if len(lines) > 20 {
		lines = lines[:20]
	}
	return "found files:\n" + strings.Join(lines, "\n") + suffixIfTrimmed(content, lines)
}

func summarizeGrep(result tools.Result) string {
	content := strings.TrimSpace(result.Content)
	lines := strings.Split(content, "\n")
	if len(lines) > 12 {
		lines = lines[:12]
	}
	return "grep matches:\n" + strings.Join(lines, "\n") + suffixIfTrimmed(content, lines)
}

func summarizeHeadTail(label, content string, headLines, tailLines int) string {
	lines := strings.Split(content, "\n")
	if len(lines) <= headLines+tailLines+1 {
		return label + ":\n" + content
	}
	head := lines[:headLines]
	tail := lines[len(lines)-tailLines:]
	return label + ":\n" + strings.Join(head, "\n") + "\n...(truncated)...\n" + strings.Join(tail, "\n")
}

func suffixIfTrimmed(original string, shown []string) string {
	if len(strings.Split(original, "\n")) > len(shown) {
		return "\n...(truncated)"
	}
	return ""
}
