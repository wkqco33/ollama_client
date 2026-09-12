package cmd

import (
	"strings"

	"github.com/wkqco33/wcli"
)

// globalFlagSpecs는 루트의 persistent 플래그를 "이름 → 값 사용 여부" 맵으로 만든다.
// 플래그 목록을 직접 중복 관리하지 않아 플래그 추가 시 누락이 생기지 않는다.
func globalFlagSpecs(root *wcli.Command) map[string]bool {
	specs := make(map[string]bool)
	for _, flag := range root.PersistentFlags().All() {
		takesValue := flag.Type != wcli.TypeBool
		specs[flag.Name] = takesValue
		if flag.Shorthand != "" {
			specs[flag.Shorthand] = takesValue
		}
	}
	return specs
}

// normalizeArgs는 서브커맨드 앞에 온 전역 플래그를 뒤로 옮긴다.
//
// 상위 CLI 프레임워크는 첫 토큰이 서브커맨드인지 먼저 확인하므로,
// `ollac --model llama3.2 chat "hi"`처럼 전역 플래그를 앞에 쓰면
// 명령이 실행되지 않고 도움말만 출력됐다. 전역 플래그를 서브커맨드 뒤로
// 재배치해 플래그 위치와 무관하게 동일하게 동작하도록 만든다.
func normalizeArgs(args []string, globalFlags map[string]bool) []string {
	var leading []string // 커맨드 진입 전에 온 전역 플래그(값 포함)
	var others []string  // 그 밖의 토큰(그대로 순서 유지)

	i := 0
	for ; i < len(args); i++ {
		arg := args[i]

		if arg == "--" || !strings.HasPrefix(arg, "-") {
			break
		}

		name, inline := flagTokenName(arg)
		takesValue, isGlobal := globalFlags[name]
		if !isGlobal {
			// 전역 플래그가 아니면 기존처럼 앞에 두어 프레임워크가 오류를 내게 한다.
			others = append(others, arg)
			continue
		}

		leading = append(leading, arg)
		if takesValue && !inline && i+1 < len(args) {
			i++
			leading = append(leading, args[i])
		}
	}

	if i >= len(args) {
		return args // 커맨드가 없으면(도움말/버전 등) 손대지 않는다
	}

	out := make([]string, 0, len(args))
	out = append(out, others...)
	out = append(out, args[i:]...)
	out = append(out, leading...)
	return out
}

// flagTokenName은 `--name`, `--name=value`, `-n`, `-n=value` 토큰에서 플래그 이름과
// 인라인 값 사용 여부를 반환한다.
func flagTokenName(arg string) (name string, hasInlineValue bool) {
	if strings.HasPrefix(arg, "--") {
		name = arg[2:]
	} else {
		name = arg[1:]
	}

	if idx := strings.IndexByte(name, '='); idx >= 0 {
		return name[:idx], true
	}
	return name, false
}
