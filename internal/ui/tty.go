package ui

import (
	"io"
	"os"

	"github.com/mattn/go-isatty"
)

// isTTYWriter는 w가 실제 터미널인지 판별한다.
// 문자 장치이기만 한 /dev/null, 리다이렉트된 파일 등은 터미널로 취급하지 않는다.
func isTTYWriter(w io.Writer) bool {
	file, ok := w.(*os.File)
	if !ok {
		return false
	}
	return isTerminalFile(file)
}

// isTTYReader는 r이 실제 터미널인지 판별한다.
func isTTYReader(r io.Reader) bool {
	file, ok := r.(*os.File)
	if !ok {
		return false
	}
	return isTerminalFile(file)
}

func isTerminalFile(file *os.File) bool {
	fd := file.Fd()
	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}
