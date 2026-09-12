package cmd

import (
	"fmt"
	"sort"
	"strings"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/apperrors"
)

const (
	rootCommandPath = "ollac"
	docsURL         = "https://github.com/wkqco33/ollama_client#readme"
	issuesURL       = "https://github.com/wkqco33/ollama_client/issues"
)

// helpExamples는 하위 커맨드 도움말 하단에 출력할 실행 예시다.
// Long 본문에 이미 예시가 있는 커맨드는 중복을 피하기 위해 넣지 않는다.
var helpExamples = map[string][]string{
	"ollac chat": {
		"ollac chat \"질문\"",
		"ollac chat --session <id> \"이어서 질문\"",
	},
	"ollac config":             {"ollac config init", "ollac config set model llama3.2"},
	"ollac config show":        {"ollac config show"},
	"ollac config profile":     {"ollac config profile --model gemma3:4b"},
	"ollac config set":         {"ollac config set model llama3.2", "ollac config set profile small"},
	"ollac config set model":   {"ollac config set model llama3.2", "ollac config set model"},
	"ollac config set profile": {"ollac config set profile small"},
	"ollac version":            {"ollac version", "ollac version --json"},
	"ollac model list":         {"ollac model list", "ollac model list --json"},
	"ollac mcp list":           {"ollac mcp list", "ollac mcp list --json"},
	"ollac mcp tools":          {"ollac mcp tools --server docs"},
	"ollac mcp health":         {"ollac mcp health --server docs"},
	"ollac session list":       {"ollac session list --limit 5", "ollac session list --interactive"},
	"ollac session show":       {"ollac session show <id>"},
	"ollac session fork":       {"ollac session fork <id>"},
	"ollac session replay":     {"ollac session replay <id> --from-step 2"},
	"ollac preset list":        {"ollac preset list", "ollac preset list --json"},
	"ollac preset show":        {"ollac preset show explain"},
	"ollac clean":              {"ollac clean --dry-run", "ollac clean --all --yes"},
	"ollac rag search":         {"ollac rag search \"auth\""},
	"ollac rag index":          {"ollac rag index ."},
	"ollac model benchmark":    {"ollac model benchmark llama3.2"},
	"ollac rag query":          {"ollac rag query \"How is the client initialized?\""},
}

// commandRegistry는 커맨드 트리의 전체 실행 경로를 보관한다.
// 도움말의 실행 경로 표기와 알 수 없는 명령 사전 검출에 사용한다.
type commandRegistry struct {
	paths    map[*wcli.Command]string
	children map[string]map[string]bool
}

func newCommandRegistry() *commandRegistry {
	return &commandRegistry{
		paths:    make(map[*wcli.Command]string),
		children: make(map[string]map[string]bool),
	}
}

// register는 커맨드와 하위 커맨드의 전체 실행 경로를 등록한 뒤,
// 전체 실행 경로·예시·문서 링크가 포함된 도움말 템플릿을 설정한다.
func (r *commandRegistry) register(cmd *wcli.Command, path string, subs ...*wcli.Command) {
	r.paths[cmd] = path
	if len(subs) > 0 {
		if r.children[path] == nil {
			r.children[path] = make(map[string]bool, len(subs))
		}
		for _, sub := range subs {
			r.children[path][sub.Name()] = true
		}
		cmd.AddCommand(subs...)
	}

	r.applyHelp(cmd, path)

	for _, sub := range subs {
		childPath := path + " " + sub.Name()
		r.paths[sub] = childPath
		r.applyHelp(sub, childPath)
	}
}

func (r *commandRegistry) applyHelp(cmd *wcli.Command, path string) {
	cmd.HelpTemplate = helpTemplate(path, commandArgs(cmd.Use), len(r.children[path]) > 0)
}

// commandArgs는 Use에서 첫 토큰(커맨드 이름) 뒤의 인자 표기를 추출한다.
func commandArgs(use string) string {
	if i := strings.IndexByte(use, ' '); i >= 0 {
		return use[i+1:]
	}
	return ""
}

// validate는 위치 인자로 지정된 커맨드 경로가 실제로 존재하는지 검사한다.
// 하위 커맨드를 가진 커맨드에 알 수 없는 이름이 오면 사용법 오류(종료 코드 2)로 실패시킨다.
func (r *commandRegistry) validate(args []string) error {
	path := rootCommandPath
	entered := false

	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			if !entered {
				continue // 커맨드 진입 전의 전역 플래그는 건너뛴다
			}
			break // 커맨드 진입 후 첫 플래그부터는 값 해석을 시도하지 않는다
		}

		children := r.children[path]
		if len(children) == 0 {
			break // 리프 커맨드: 남은 토큰은 인자다
		}
		if !children[arg] {
			return unknownCommandError(path, arg, children)
		}

		path += " " + arg
		entered = true
	}

	return nil
}

func unknownCommandError(parentPath, input string, children map[string]bool) error {
	names := make([]string, 0, len(children))
	for name := range children {
		names = append(names, name)
	}
	sort.Strings(names)

	var b strings.Builder
	fmt.Fprintf(&b, "알 수 없는 명령입니다: %s %s", parentPath, input)
	if suggestion := nearestCommand(input, names); suggestion != "" {
		fmt.Fprintf(&b, "\n\n혹시 이 명령을 찾으셨나요?\n  %s %s", parentPath, suggestion)
	}
	b.WriteString("\n\n사용 가능한 명령:\n  ")
	b.WriteString(strings.Join(names, "\n  "))

	return apperrors.New(apperrors.KindUsage, "cmd.validate", b.String(), nil)
}

// nearestCommand는 Levenshtein 거리가 2 이하이거나 접두 관계인 후보를 하나 반환한다.
func nearestCommand(input string, names []string) string {
	best := ""
	bestDistance := 3
	for _, name := range names {
		distance := levenshtein(input, name)
		if strings.HasPrefix(name, input) || strings.HasPrefix(input, name) {
			distance = 0
		}
		if distance < bestDistance {
			best, bestDistance = name, distance
		}
	}
	return best
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) < len(rb) {
		ra, rb = rb, ra
	}

	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr := make([]int, len(rb)+1)
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			curr[j] = minInt3(curr[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev = curr
	}
	return prev[len(rb)]
}

func minInt3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

// helpTemplate은 전체 실행 경로 사용법·예시·문서 링크를 포함한 도움말 템플릿을 만든다.
func helpTemplate(path, args string, hasSubCommands bool) string {
	usage := escapeHelpMarkup(path)
	if args != "" {
		usage += " " + escapeHelpMarkup(args)
	}
	if hasSubCommands {
		usage += " [command]"
	}
	usage += " [flags]"

	tmpl := strings.Replace(wcli.DefaultHelpTemplate, "{{.UsageLine}}", usage, 1)
	tmpl = strings.Replace(tmpl, "{{cleanUse .Use}}", escapeHelpMarkup(path), 1)

	var b strings.Builder
	b.WriteString(tmpl)
	if examples := helpExamples[path]; len(examples) > 0 {
		b.WriteString("\n[bold][yellow]예시:[/yellow][/bold]\n")
		for _, example := range examples {
			b.WriteString("  " + escapeHelpMarkup(example) + "\n")
		}
	}
	b.WriteString("\n[dim]문서:[/dim] " + docsURL + "\n")
	b.WriteString("[dim]이슈:[/dim] " + issuesURL + "\n")
	return b.String()
}

// escapeHelpMarkup은 마크업 태그로 해석되지 않도록 '['를 이스케이프한다.
func escapeHelpMarkup(s string) string {
	return strings.ReplaceAll(s, "[", "\\[")
}
