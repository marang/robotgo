package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"go.izoone.com/robotgo/agent"
)

const (
	visualProviderNone     = ""
	visualProviderTypeSafe = "typesafe"

	defaultTypeSafeEndpoint  = "https://api.typesafe.ai/v1/systemone"
	defaultTypeSafeModel     = "jev-latest"
	defaultTypeSafeTimeoutMS = 10000
	maxTypeSafeResponseBytes = 1 << 20
	typeSafeImagesHeader     = "TypeSafe-Danger-Zone-Images"
)

type visualProviderOptions struct {
	provider        string
	typeSafeKeyEnv  string
	typeSafeKeyFile string
	typeSafeModel   string
	typeSafeURL     string
	timeoutMS       int
}

type typeSafeVisualProvider struct {
	endpoint string
	model    string
	client   *http.Client

	mu     sync.Mutex
	apiKey []byte
	closed bool
}

func newVisualProvider(opts visualProviderOptions, policy agent.Policy, allowImageContent bool) (agent.VisualJudgmentProvider, func(), error) {
	switch opts.provider {
	case visualProviderNone:
		if opts.typeSafeKeyEnv != "" || opts.typeSafeKeyFile != "" {
			return nil, func() {}, fmt.Errorf("typesafe key flags require -visual-provider=typesafe")
		}
		return nil, func() {}, nil
	case visualProviderTypeSafe:
		if !allowImageContent {
			return nil, func() {}, fmt.Errorf("-visual-provider=typesafe requires -allow-image-content")
		}
		if !policyAllowsOperation(policy, agent.OperationJudgeVisual) {
			return nil, func() {}, fmt.Errorf("-visual-provider=typesafe requires desktop.judge-visual in policy")
		}
		key, err := loadSecretFromEnvOrFile(opts.typeSafeKeyEnv, opts.typeSafeKeyFile, "typesafe API key")
		if err != nil {
			return nil, func() {}, err
		}
		endpoint := opts.typeSafeURL
		if endpoint == "" {
			endpoint = defaultTypeSafeEndpoint
		}
		parsedURL, err := url.Parse(endpoint)
		if err != nil || parsedURL.Host == "" {
			clear(key)
			return nil, func() {}, fmt.Errorf("invalid -typesafe-endpoint %q", endpoint)
		}
		switch parsedURL.Scheme {
		case "https":
		case "http":
			host := parsedURL.Hostname()
			ip := net.ParseIP(host)
			if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
				clear(key)
				return nil, func() {}, fmt.Errorf("refusing plaintext http:// -typesafe-endpoint for non-loopback host %q (https:// required)", host)
			}
		default:
			clear(key)
			return nil, func() {}, fmt.Errorf("invalid -typesafe-endpoint scheme %q (expected https)", parsedURL.Scheme)
		}
		model := opts.typeSafeModel
		if model == "" {
			model = defaultTypeSafeModel
		}
		timeoutMS := opts.timeoutMS
		if timeoutMS <= 0 {
			timeoutMS = defaultTypeSafeTimeoutMS
		}
		p := &typeSafeVisualProvider{
			endpoint: endpoint,
			model:    model,
			client: &http.Client{
				Timeout: time.Duration(timeoutMS) * time.Millisecond,
				CheckRedirect: func(*http.Request, []*http.Request) error {
					return http.ErrUseLastResponse
				},
			},
			apiKey: key,
		}
		return p, p.Close, nil
	default:
		return nil, func() {}, fmt.Errorf("unsupported -visual-provider %q (expected empty or typesafe)", opts.provider)
	}
}

func loadSecretFromEnvOrFile(envName, filePath, label string) ([]byte, error) {
	if (envName == "") == (filePath == "") {
		return nil, fmt.Errorf("%s requires exactly one of env var or mode-0600 file", label)
	}
	var raw []byte
	if envName != "" {
		v, ok := os.LookupEnv(envName)
		if !ok {
			return nil, fmt.Errorf("%s environment variable %q is not set", label, envName)
		}
		raw = []byte(v)
	} else {
		if filePath == policyStdinPath {
			return nil, fmt.Errorf("%s file cannot be stdin (-)", label)
		}
		f, err := openPrivateSecretFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("open %s file: %w", label, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxTokenBytes+1))
		closeErr := f.Close()
		if readErr != nil || closeErr != nil {
			clear(data)
			return nil, fmt.Errorf("read %s file: %w", label, errors.Join(readErr, closeErr))
		}
		if len(data) > maxTokenBytes {
			clear(data)
			return nil, fmt.Errorf("%s exceeds %d-byte limit", label, maxTokenBytes)
		}
		raw = data
	}
	trimmed := bytes.TrimRight(raw, "\r\n")
	out := append([]byte(nil), trimmed...)
	clear(raw)
	if len(out) == 0 || bytes.ContainsAny(out, "\r\n") {
		clear(out)
		return nil, fmt.Errorf("%s must be a non-empty single line", label)
	}
	return out, nil
}

func (p *typeSafeVisualProvider) Name() string  { return "typesafe-jev" }
func (p *typeSafeVisualProvider) Model() string { return p.model }

func (p *typeSafeVisualProvider) Close() {
	p.mu.Lock()
	clear(p.apiKey)
	p.apiKey = nil
	p.closed = true
	p.mu.Unlock()
	if p.client != nil {
		p.client.CloseIdleConnections()
	}
}

type typeSafeAsset struct {
	Type string `json:"type"`
	Part string `json:"part"`
}

type typeSafeQuestion struct {
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria,omitempty"`
}

type typeSafeRequest struct {
	Model     string                      `json:"model"`
	State     map[string]string           `json:"state"`
	Assets    map[string]typeSafeAsset    `json:"assets"`
	Questions map[string]typeSafeQuestion `json:"questions"`
}

type typeSafeBoxEdges struct {
	Top    float64 `json:"top"`
	Bottom float64 `json:"bottom"`
	Left   float64 `json:"left"`
	Right  float64 `json:"right"`
}

type typeSafeRawAnswer struct {
	Type          string             `json:"type"`
	Noul          float64            `json:"noul"`
	Choice        string             `json:"choice"`
	Confidence    float64            `json:"confidence"`
	Probabilities map[string]float64 `json:"probabilities"`
	Box           *typeSafeBoxEdges  `json:"box"`
}

type typeSafeResponse struct {
	Model   string                       `json:"model"`
	Answers map[string]typeSafeRawAnswer `json:"answers"`
}

type clearingByteReader struct {
	mu   sync.Mutex
	data []byte
	pos  int
}

func (r *clearingByteReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.data == nil || r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

func (r *clearingByteReader) Close() error {
	r.mu.Lock()
	clear(r.data)
	r.data = nil
	r.pos = 0
	r.mu.Unlock()
	return nil
}

func (p *typeSafeVisualProvider) JudgeVisual(
	ctx context.Context,
	imageJPEG []byte,
	_, _ int,
	questions map[string]agent.VisualJudgmentQuestion,
) (agent.VisualJudgmentProviderResponse, error) {
	p.mu.Lock()
	if p.closed || len(p.apiKey) == 0 {
		p.mu.Unlock()
		return agent.VisualJudgmentProviderResponse{}, errors.New("typesafe visual provider is closed")
	}
	authHeader := "Bearer " + string(p.apiKey)
	p.mu.Unlock()

	const (
		assetRef = "frame-image"
		partName = "frame"
	)
	tsQuestions := make(map[string]typeSafeQuestion, len(questions))
	for id, q := range questions {
		instr := q.Instructions
		if !strings.Contains(instr, "`frame`") && !strings.Contains(instr, assetRef) {
			instr = instr + " (evaluate the screenshot in `frame`)"
		}
		tsQ := typeSafeQuestion{
			Type:         string(q.Kind),
			Instructions: instr,
		}
		if len(q.Criteria) > 0 {
			tsQ.Criteria = q.Criteria
		}
		tsQuestions[id] = tsQ
	}
	reqPayload := typeSafeRequest{
		Model: p.model,
		State: map[string]string{"frame": assetRef},
		Assets: map[string]typeSafeAsset{
			assetRef: {Type: "image", Part: partName},
		},
		Questions: tsQuestions,
	}
	reqJSON, err := json.Marshal(reqPayload)
	if err != nil {
		return agent.VisualJudgmentProviderResponse{}, fmt.Errorf("marshal typesafe request: %w", err)
	}

	var body bytes.Buffer
	body.Grow(len(reqJSON) + len(imageJPEG) + 1024)
	mw := multipart.NewWriter(&body)

	reqPartHeader := make(textproto.MIMEHeader)
	reqPartHeader.Set("Content-Disposition", `form-data; name="request"`)
	reqPartHeader.Set("Content-Type", "application/json")
	reqPart, err := mw.CreatePart(reqPartHeader)
	if err != nil {
		clear(body.Bytes())
		return agent.VisualJudgmentProviderResponse{}, fmt.Errorf("create request multipart: %w", err)
	}
	if _, err := reqPart.Write(reqJSON); err != nil {
		clear(body.Bytes())
		return agent.VisualJudgmentProviderResponse{}, err
	}

	imgPartHeader := make(textproto.MIMEHeader)
	imgPartHeader.Set("Content-Disposition", `form-data; name="frame"; filename="frame.jpg"`)
	imgPartHeader.Set("Content-Type", "image/jpeg")
	imgPart, err := mw.CreatePart(imgPartHeader)
	if err != nil {
		clear(body.Bytes())
		return agent.VisualJudgmentProviderResponse{}, fmt.Errorf("create image multipart: %w", err)
	}
	if _, err := imgPart.Write(imageJPEG); err != nil {
		clear(body.Bytes())
		return agent.VisualJudgmentProviderResponse{}, err
	}
	if err := mw.Close(); err != nil {
		clear(body.Bytes())
		return agent.VisualJudgmentProviderResponse{}, err
	}

	// Ownership of body's byte slice transfers to clearingByteReader so
	// concurrent net/http writeLoop reads on ctx cancellation cannot race
	// with sensitive-buffer zeroing on Close().
	rawBody := body.Bytes()
	bodyLen := int64(len(rawBody))
	bodyReader := &clearingByteReader{data: rawBody}
	defer func() { _ = bodyReader.Close() }()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bodyReader)
	if err != nil {
		return agent.VisualJudgmentProviderResponse{}, fmt.Errorf("build typesafe request: %w", err)
	}
	httpReq.ContentLength = bodyLen
	httpReq.Header.Set("Authorization", authHeader)
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	httpReq.Header.Set(typeSafeImagesHeader, "true")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return agent.VisualJudgmentProviderResponse{}, fmt.Errorf("typesafe visual request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxTypeSafeResponseBytes+1))
	if err != nil {
		return agent.VisualJudgmentProviderResponse{}, fmt.Errorf("read typesafe response: %w", err)
	}
	if len(respBytes) > maxTypeSafeResponseBytes {
		return agent.VisualJudgmentProviderResponse{}, errors.New("typesafe response exceeded size limit")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return agent.VisualJudgmentProviderResponse{}, fmt.Errorf("typesafe API returned HTTP %d", resp.StatusCode)
	}

	var parsed typeSafeResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return agent.VisualJudgmentProviderResponse{}, fmt.Errorf("decode typesafe response: %w", err)
	}

	answers := make(map[string]agent.VisualJudgmentProviderAnswer, len(parsed.Answers))
	for id, raw := range parsed.Answers {
		ans := agent.VisualJudgmentProviderAnswer{
			Kind:          agent.VisualJudgmentKind(raw.Type),
			Probability:   raw.Noul,
			Choice:        raw.Choice,
			Confidence:    raw.Confidence,
			Probabilities: raw.Probabilities,
		}
		if raw.Box != nil {
			ans.Top = raw.Box.Top
			ans.Bottom = raw.Box.Bottom
			ans.Left = raw.Box.Left
			ans.Right = raw.Box.Right
		}
		answers[id] = ans
	}
	return agent.VisualJudgmentProviderResponse{
		Model:   parsed.Model,
		Answers: answers,
	}, nil
}
