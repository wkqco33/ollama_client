package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/wkqco33/wcli"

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
}

var rootState = &rootOptions{}

func Execute() int {
	cmd := newRootCmd()
	if err := cmd.Execute(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, apperrors.UserMessage(err, rootState.Debug))
		return apperrors.ExitCode(err)
	}

	return 0
}

func newRootCmd() *wcli.Command {
	cmd := &wcli.Command{
		Use:           "ollama-client",
		Short:         "sLLM 친화형 Ollama CLI 클라이언트",
		SilenceErrors: true,
	}

	cmd.PersistentPreRun = func(ctx *wcli.Context) error {
		return initializeRuntime(ctx, cmd)
	}

	cmd.PersistentFlags().StringVar(&rootState.ConfigPath, "config", "", "", "설정 파일 경로")
	cmd.PersistentFlags().BoolVar(&rootState.Debug, "debug", "", false, "디버그 로그 활성화")
	cmd.PersistentFlags().StringVar(&rootState.Host, "host", "", "", "Ollama 서버 주소")
	cmd.PersistentFlags().StringVar(&rootState.Model, "model", "", "", "기본 모델 이름")
	cmd.PersistentFlags().BoolVar(&rootState.ShowTrace, "show-trace", "", false, "호스트 요약 trace를 stderr에 출력")
	cmd.PersistentFlags().BoolVar(&rootState.ShowTrace, "show-thinking", "", false, "show-trace와 동일")
	cmd.PersistentFlags().BoolVar(&rootState.Think, "think", "", false, "thinking 모드 활성화")
	cmd.PersistentFlags().BoolVar(&rootState.NoThink, "no-think", "", false, "thinking 모드 비활성화")

	cmd.AddCommand(newChatCmd())
	cmd.AddCommand(newPipeCmd())
	cmd.AddCommand(newAnalyzeCmd())
	cmd.AddCommand(newGenCmd())
	cmd.AddCommand(newCommitCmd())
	cmd.AddCommand(newRewriteCmd())
	cmd.AddCommand(newBatchCmd())
	cmd.AddCommand(newPresetCmd())
	cmd.AddCommand(newConfigCmd())
	cmd.AddCommand(newRunCmd())
	cmd.AddCommand(newRAGCmd())
	cmd.AddCommand(newMCPCmd())
	cmd.AddCommand(newSessionCmd())
	cmd.AddCommand(newModelCmd())
	cmd.AddCommand(newVersionCmd())
	cmd.AddCommand(newCleanCmd())

	return cmd
}

func initializeRuntime(ctx *wcli.Context, cmd *wcli.Command) error {
	cfg, err := config.Load(rootState.ConfigPath)
	if err != nil {
		return err
	}

	if cmd.FlagsChanged("debug") {
		cfg.Debug = rootState.Debug
	}
	if cmd.FlagsChanged("host") {
		cfg.Host = rootState.Host
	}
	if cmd.FlagsChanged("model") {
		cfg.Model = rootState.Model
	}
	if cmd.FlagsChanged("think") {
		t := true
		cfg.Think = &t
	}
	if cmd.FlagsChanged("no-think") {
		f := false
		cfg.Think = &f
	}
	cfg, appliedProfile := modelprofile.Apply(cfg)
	if appliedProfile == "small" && cfg.Model != "" {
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
		ShowTrace:         rootState.ShowTrace,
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

	ctx.Context = withWriters(app.WithRuntime(ctx.Context, runtime), os.Stdout, os.Stderr)
	return nil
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
	return &wcli.Command{
		Use:   "version",
		Short: "버전 정보를 출력합니다",
		Run: func(ctx *wcli.Context) error {
			_, err := fmt.Fprintf(outWriter(ctx), "version=%s commit=%s date=%s\n", buildinfo.Version, buildinfo.Commit, buildinfo.Date)
			return err
		},
	}
}
