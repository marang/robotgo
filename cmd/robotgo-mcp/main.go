// Command robotgo-mcp serves one policy-gated RobotGo agent session over MCP.
// Stdio is the unconditional default; private mode-0600 Unix sockets and
// bearer-authenticated loopback Streamable HTTP require explicit opt-in flags.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	robotgo "go.izoone.com/robotgo"
	"go.izoone.com/robotgo/agent"
	"go.izoone.com/robotgo/agent/mcpserver"
)

const (
	maxPolicyBytes            = 1 << 20
	defaultMaxObservations    = 100
	policyStdinPath           = "-"
	policyFlagDescription     = "strict RobotGo agent policy JSON file (never read from stdin)"
	imageFlagDescription      = "allow policy-gated desktop image content to cross MCP"
	portalViewFlagDescription = "explicitly establish a consented Wayland ScreenCast session for image views"
	imageStartupNotice        = "robotgo-mcp: image content enabled; policy-approved desktop regions may be sent to the configured MCP client/model, whose retention is outside RobotGo's control\n"
	portalStartupNotice       = "robotgo-mcp: portal view requested; the desktop may ask which monitor to share with this process\n"
	commandErrorMessageBase   = "robotgo-mcp"
)

type sessionFactory func(agent.Config) (mcpserver.Session, error)

type screenCastLifecycle struct {
	start func(context.Context, robotgo.ScreenCastCaptureOptions, ...int) error
	close func() error
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := run(ctx, os.Args[1:], os.Stderr, &mcp.StdioTransport{}, func(config agent.Config) (mcpserver.Session, error) {
		return agent.NewSession(config)
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		_, _ = fmt.Fprintf(os.Stderr, "%s: %v\n", commandErrorMessageBase, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stderr io.Writer, transport mcp.Transport, newSession sessionFactory) error {
	return runWithScreenCast(ctx, args, stderr, transport, newSession, screenCastLifecycle{
		start: robotgo.StartScreenCastCapture,
		close: robotgo.CloseScreenCastCapture,
	})
}

func runWithScreenCast(
	ctx context.Context,
	args []string,
	stderr io.Writer,
	transport mcp.Transport,
	newSession sessionFactory,
	screenCast screenCastLifecycle,
) (returnErr error) {
	flags := flag.NewFlagSet(commandErrorMessageBase, flag.ContinueOnError)
	flags.SetOutput(stderr)
	policyPath := flags.String("policy", "", policyFlagDescription)
	allowImageContent := flags.Bool("allow-image-content", false, imageFlagDescription)
	startPortalView := flags.Bool("start-portal-view", false, portalViewFlagDescription)
	transportMode := flags.String("transport", transportStdio, "MCP transport mode: stdio (default), unix, or http")
	unixSocket := flags.String("unix-socket", "", "private mode-0600 Unix domain socket path for -transport=unix")
	httpListen := flags.String("http-listen", "", "loopback address (127.0.0.1:<port> or [::1]:<port>) for -transport=http")
	httpTokenEnv := flags.String("http-token-env", "", "environment variable holding bearer token for -transport=http")
	httpTokenFile := flags.String("http-token-file", "", "mode-0600 file holding bearer token for -transport=http")
	httpTokenFD := flags.Int("http-token-fd", -1, "file descriptor (>=3) holding bearer token for -transport=http")
	enableFrameStream := flags.Bool("enable-frame-stream", false, "expose authenticated damage-throttled JPEG frame endpoints on -transport=http (requires -allow-image-content)")
	visualProvider := flags.String("visual-provider", visualProviderNone, "optional visual judgment provider (empty=disabled/zero-network, or typesafe)")
	typeSafeKeyEnv := flags.String("typesafe-api-key-env", "", "environment variable holding TypeSafe API key for -visual-provider=typesafe")
	typeSafeKeyFile := flags.String("typesafe-api-key-file", "", "mode-0600 file holding TypeSafe API key for -visual-provider=typesafe")
	typeSafeModel := flags.String("typesafe-model", defaultTypeSafeModel, "TypeSafe System One model name (default: jev-latest)")
	typeSafeEndpoint := flags.String("typesafe-endpoint", defaultTypeSafeEndpoint, "TypeSafe System One endpoint URL")
	typeSafeTimeoutMS := flags.Int("typesafe-timeout-ms", defaultTypeSafeTimeoutMS, "TypeSafe HTTP request timeout in milliseconds")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	tOpts := transportOptions{
		mode:              *transportMode,
		unixSocket:        *unixSocket,
		httpListen:        *httpListen,
		httpTokenEnv:      *httpTokenEnv,
		httpTokenFile:     *httpTokenFile,
		httpTokenFD:       *httpTokenFD,
		enableFrameStream: *enableFrameStream,
	}
	if tOpts.mode == transportStdio && transport == nil {
		return fmt.Errorf("nil MCP transport")
	}
	if newSession == nil {
		return fmt.Errorf("nil agent session factory")
	}

	policy, err := policyFromFile(*policyPath)
	if err != nil {
		return err
	}
	if err := agent.ValidatePolicy(policy); err != nil {
		return fmt.Errorf("validate policy: %w", err)
	}
	if err := validateTransportOptions(tOpts, policy, *allowImageContent); err != nil {
		return err
	}
	vProvider, cleanupVisualProvider, err := newVisualProvider(visualProviderOptions{
		provider:        *visualProvider,
		typeSafeKeyEnv:  *typeSafeKeyEnv,
		typeSafeKeyFile: *typeSafeKeyFile,
		typeSafeModel:   *typeSafeModel,
		typeSafeURL:     *typeSafeEndpoint,
		timeoutMS:       *typeSafeTimeoutMS,
	}, policy, *allowImageContent)
	if err != nil {
		return err
	}
	defer cleanupVisualProvider()
	if *startPortalView && !*allowImageContent {
		return fmt.Errorf("-start-portal-view requires -allow-image-content")
	}
	if *startPortalView && !policyAllowsOperation(policy, agent.OperationView) {
		return fmt.Errorf("-start-portal-view requires desktop.view in policy")
	}
	if *startPortalView && !policy.AllowPortalView {
		return fmt.Errorf("-start-portal-view requires allow_portal_view in policy")
	}
	if *allowImageContent {
		if _, err := io.WriteString(stderr, imageStartupNotice); err != nil {
			return fmt.Errorf("write image-content startup notice: %w", err)
		}
	}
	if *startPortalView {
		if screenCast.start == nil || screenCast.close == nil {
			return fmt.Errorf("portal-view lifecycle is unavailable")
		}
		if _, err := io.WriteString(stderr, portalStartupNotice); err != nil {
			return fmt.Errorf("write portal-view startup notice: %w", err)
		}
		options := robotgo.ScreenCastCaptureOptions{
			Sources: robotgo.ScreenCastSourceMonitor,
			Cursor:  robotgo.ScreenCastCursorHidden,
			Persist: robotgo.ScreenCastPersistNone,
		}
		if err := screenCast.start(ctx, options); err != nil {
			return fmt.Errorf("start consented portal view: %w", err)
		}
		defer func() {
			if err := screenCast.close(); err != nil {
				returnErr = errors.Join(returnErr, fmt.Errorf("close consented portal view: %w", err))
			}
		}()
	}
	session, err := newSession(agent.Config{Policy: policy, VisualJudgmentProvider: vProvider})
	if err != nil {
		return fmt.Errorf("create agent session: %w", err)
	}
	server, err := mcpserver.NewWithOptions(session, mcpserver.Options{AllowImageContent: *allowImageContent})
	if err != nil {
		_ = session.Close()
		return fmt.Errorf("create MCP server: %w", err)
	}
	switch tOpts.mode {
	case "", transportStdio:
		return server.Run(ctx, transport)
	case transportUnix:
		return serveUnixSocket(ctx, stderr, server, tOpts.unixSocket)
	case transportHTTP:
		return serveStreamableHTTP(ctx, stderr, server, tOpts)
	default:
		_ = server.Close()
		return fmt.Errorf("unsupported -transport %q", tOpts.mode)
	}
}

func policyAllowsOperation(policy agent.Policy, operation agent.Operation) bool {
	for _, allowed := range policy.AllowedOperations {
		if allowed == operation {
			return true
		}
	}
	return false
}

func defaultPolicy() agent.Policy {
	return agent.Policy{
		AllowedOperations: []agent.Operation{agent.OperationObserve},
		MaxObservations:   defaultMaxObservations,
	}
}

func policyFromFile(path string) (policy agent.Policy, returnErr error) {
	if path == "" {
		return defaultPolicy(), nil
	}
	if path == policyStdinPath {
		return agent.Policy{}, fmt.Errorf("policy must be a file path, not stdin")
	}
	file, err := os.Open(path)
	if err != nil {
		return agent.Policy{}, fmt.Errorf("open policy: %w", err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("close policy: %w", err))
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return agent.Policy{}, fmt.Errorf("inspect policy: %w", err)
	}
	if !info.Mode().IsRegular() {
		return agent.Policy{}, fmt.Errorf("policy must be a regular file")
	}

	data, err := io.ReadAll(io.LimitReader(file, maxPolicyBytes+1))
	if err != nil {
		return agent.Policy{}, fmt.Errorf("read policy: %w", err)
	}
	if len(data) > maxPolicyBytes {
		return agent.Policy{}, fmt.Errorf("policy exceeds %d-byte limit", maxPolicyBytes)
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&policy); err != nil {
		return agent.Policy{}, fmt.Errorf("decode policy: %w", err)
	}
	if err := requireJSONEOF(decoder); err != nil {
		return agent.Policy{}, err
	}
	return policy, nil
}

func requireJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("decode policy: multiple JSON values")
		}
		return fmt.Errorf("decode policy: trailing data: %w", err)
	}
	return nil
}
