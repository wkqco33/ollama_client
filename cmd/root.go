package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/wkqco33/wcli"
	"github.com/wkqco33/wcli/rich"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/buildinfo"
	"ollama_client/internal/config"
	"ollama_client/internal/logging"
	"ollama_client/internal/modelprofile"
)

type rootOptions struct {
	ConfigPath string
	Debug      bool
	Host       string
	Model      string
	ShowTrace  bool
	Think      bool
	NoThink    bool
	Quiet      bool
	NoColor    bool
	NoInput    bool
	Yes        bool
}

func Execute() int {
	opts := &rootOptions{}
	cmd, registry := newRootCommand(opts)

	args := normalizeArgs(os.Args[1:], globalFlagSpecs(cmd))
	applyColorPreference(opts, args)

	if err := registry.validate(args); err != nil {
		fmt.Fprintln(os.Stderr, apperrors.UserMessage(err, opts.Debug))
		return apperrors.ExitCode(err)
	}

	if err := cmd.Execute(args); err != nil {
		fmt.Fprintln(os.Stderr, apperrors.UserMessage(err, opts.Debug))
		return apperrors.ExitCode(err)
	}

	return 0
}

// newRootCmd는 커맨드 트리만 필요한 호출자(주로 테스트)를 위한 얇은 래퍼다.
func newRootCmd(opts *rootOptions) *wcli.Command {
	cmd, _ := newRootCommand(opts)
	return cmd
}

func newRootCommand(opts *rootOptions) (*wcli.Command, *commandRegistry) {
	registry := newCommandRegistry()

	cmd := &wcli.Command{
		Use:           rootCommandPath,
		Short:         "sLLM 친화형 Ollama CLI 클라이언트",
		Version:       buildinfo.Version,
		SilenceErrors: true,
	}

	cmd.PersistentPreRun = func(ctx *wcli.Context) error {
		return initializeRuntime(ctx, cmd, opts)
	}

	cmd.PersistentFlags().StringVar(&opts.ConfigPath, "config", "", "", "설정 파일 경로")
	cmd.PersistentFlags().BoolVar(&opts.Debug, "debug", "d", false, "디버그 로그 활성화")
	cmd.PersistentFlags().StringVar(&opts.Host, "host", "", "", "Ollama 서버 주소")
	cmd.PersistentFlags().StringVar(&opts.Model, "model", "", "", "기본 모델 이름")
	cmd.PersistentFlags().BoolVar(&opts.ShowTrace, "show-trace", "", false, "호스트 요약 trace를 stderr에 출력")
	cmd.PersistentFlags().BoolVar(&opts.ShowTrace, "show-thinking", "", false, "show-trace와 동일")
	cmd.PersistentFlags().BoolVar(&opts.Think, "think", "", false, "thinking 모드 활성화")
	cmd.PersistentFlags().BoolVar(&opts.NoThink, "no-think", "", false, "thinking 모드 비활성화")
	cmd.PersistentFlags().BoolVar(&opts.Quiet, "quiet", "q", false, "진행·상태 메시지를 출력하지 않습니다")
	cmd.PersistentFlags().BoolVar(&opts.NoColor, "no-color", "", false, "색상 출력을 끕니다 (NO_COLOR 환경변수와 동일)")
	cmd.PersistentFlags().BoolVar(&opts.NoInput, "no-input", "", false, "모든 대화형 프롬프트를 금지합니다")
	cmd.PersistentFlags().BoolVar(&opts.Yes, "yes", "y", false, "확인 프롬프트를 자동 승인합니다 (비대화형/CI용)")

	registry.register(cmd, rootCommandPath,
		newChatCmd(),
		newPipeCmd(),
		newAnalyzeCmd(),
		newGenCmd(),
		newCommitCmd(),
		newRewriteCmd(),
		newBatchCmd(),
		newPresetCmd(registry, rootCommandPath+" preset"),
		newConfigCmd(registry, rootCommandPath+" config"),
		newRunCmd(),
		newRAGCmd(registry, rootCommandPath+" rag"),
		newMCPCmd(registry, rootCommandPath+" mcp"),
		newSessionCmd(registry, rootCommandPath+" session"),
		newModelCmd(registry, rootCommandPath+" model"),
		newVersionCmd(),
		newCleanCmd(),
	)

	return cmd, registry
}

func initializeRuntime(ctx *wcli.Context, cmd *wcli.Command, opts *rootOptions) error {
	noColor := applyColorPreference(opts, nil)

	cfg, err := config.Load(opts.ConfigPath)
	if err != nil {
		return err
	}

	cfg = applyFlagOverrides(cfg, cmd, opts)
	cfg, appliedProfile := modelprofile.Apply(cfg)
	if appliedProfile == "small" && cfg.Model != "" && !opts.Quiet {
		fmt.Fprintf(errWriter(ctx),
			"[small 모델] '%s' 감지: MaxSteps=%d, budget=%d, RAG 비활성화, temperature=%.1f\n",
			cfg.Model, cfg.MaxSteps, cfg.ContextCharBudget, smallTemp(cfg.ModelOptions),
		)
	}

	logger := logging.New(cfg.Debug, os.Stderr)
	traceID, err := logging.NewTraceID()
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "cmd.initializeRuntime", "trace id 생성에 실패했습니다", err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		return apperrors.New(apperrors.KindIO, "cmd.initializeRuntime", "현재 작업 디렉터리를 읽지 못했습니다", err)
	}

	agentMDData, _ := os.ReadFile(config.DefaultAgentMDPath(cfg.Path))
	agentSystemPrompt := strings.TrimSpace(string(agentMDData))

	runtime := &app.Runtime{
		Config:            cfg,
		Logger:            logger.With("trace_id", traceID),
		TraceID:           traceID,
		WorkDir:           workDir,
		ShowTrace:         opts.ShowTrace,
		Quiet:             opts.Quiet,
		NoInput:           opts.NoInput,
		NoColor:           noColor,
		Yes:               opts.Yes,
		AgentSystemPrompt: agentSystemPrompt,
	}

	runtime.Logger.Debug("runtime initialized",
		"config_path", cfg.Path,
		"host", cfg.Host,
		"model", cfg.Model,
		"model_profile", appliedProfile,
		"debug", cfg.Debug,
		"work_dir", workDir,
		"agent_md", agentSystemPrompt != "",
	)

	// 표준 입출력 대상과 런타임을 컨텍스트에 주입한다.
	ctx.Context = withIO(app.WithRuntime(ctx.Context, runtime), os.Stdin, os.Stdout, os.Stderr)
	return nil
}

// applyColorPreference는 --no-color(명시 플래그 또는 인자 스캔) 및 TERM=dumb 환경에서
// ANSI 출력을 끄고, 최종 색상 사용 여부를 반환한다.
func applyColorPreference(opts *rootOptions, args []string) bool {
	noColor := opts.NoColor
	if !noColor {
		for _, arg := range args {
			if arg == "--no-color" {
				noColor = true
				break
			}
		}
	}
	if !noColor && strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb") {
		noColor = true
	}

	rich.NoColor = noColor
	return noColor
}

// applyFlagOverrides는 명령줄 플래그가 명시적으로 변경됐을 때만 설정을 덮어쓴다.
func applyFlagOverrides(cfg config.Config, cmd *wcli.Command, opts *rootOptions) config.Config {
	if cmd.FlagsChanged("debug") {
		cfg.Debug = opts.Debug
	}
	if cmd.FlagsChanged("host") {
		cfg.Host = opts.Host
	}
	if cmd.FlagsChanged("model") {
		cfg.Model = opts.Model
	}
	if cmd.FlagsChanged("think") {
		t := true
		cfg.Think = &t
	}
	if cmd.FlagsChanged("no-think") {
		f := false
		cfg.Think = &f
	}
	return cfg
}

func smallTemp(opts map[string]any) float64 {
	if v, ok := opts["temperature"]; ok {
		if f, ok := v.(float64); ok {
			return f
		}
	}
	return 0
}

func newVersionCmd() *wcli.Command {
	var jsonOut bool

	cmd := &wcli.Command{
		Use:   "version",
		Short: "버전 정보를 출력합니다",
		Run: func(ctx *wcli.Context) error {
			out := outWriter(ctx)
			if jsonOut {
				_, err := fmt.Fprintf(out,
					"{\"version\":%q,\"commit\":%q,\"date\":%q}\n",
					buildinfo.Version, buildinfo.Commit, buildinfo.Date)
				return err
			}
			_, err := fmt.Fprintf(out, "version=%s commit=%s date=%s\n", buildinfo.Version, buildinfo.Commit, buildinfo.Date)
			return err
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", "", false, "기계 판독용 JSON으로 출력합니다")
	return cmd
}
