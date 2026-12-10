package tiktok

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"

	domain "live-recorder/internal/domain"
	platform "live-recorder/internal/platform"
)

type tiktokClient struct {
	httpClient *http.Client
	baseURL    string
	timeout    time.Duration
}

// ClientOption configures the TikTok client.
type ClientOption func(*tiktokClient)

// WithHTTPClient sets a custom http.Client.
func WithHTTPClient(httpClient *http.Client) ClientOption {
	return func(c *tiktokClient) {
		c.httpClient = httpClient
	}
}

// WithBaseURL overrides the base URL (useful for testing).
func WithBaseURL(baseURL string) ClientOption {
	return func(c *tiktokClient) {
		c.baseURL = baseURL
	}
}

func NewClient(timeout time.Duration, opts ...ClientOption) platform.Client {
	c := &tiktokClient{
		httpClient: &http.Client{Timeout: timeout},
		baseURL:    "https://www.tiktok.com/api-live/user/room",
		timeout:    timeout,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (t *tiktokClient) ID() string { return "tiktok" }

func (t *tiktokClient) Name() string { return "TikTok" }

var nameRegex = regexp.MustCompile(`^[A-Za-z0-9_.]{2,24}$`)

func (t *tiktokClient) ValidateUserID(userID string) error {
	if !nameRegex.MatchString(userID) {
		return errors.New("userID inválido: debe tener entre 2 y 24 caracteres y solo puede contener letras, números, guiones bajos (_) y puntos (.)")
	}
	return nil
}

func (t *tiktokClient) GetLiveStatus(ctx context.Context, userID string) (platform.LiveStatus, []string, error) {
	body, err := t.doRequest(ctx, t.baseURL, userID)
	if err != nil {
		return platform.LiveStatus{}, nil, err
	}
	status, err := ParseLiveStatus(body, userID)
	if err != nil {
		return platform.LiveStatus{}, nil, err
	}
	// TODO: obtain the real quality list from TikTok.
	return status, []string{"worst"}, nil
}

func (t *tiktokClient) GetLiveURL(ctx context.Context, userID string) (string, error) {
	return fmt.Sprintf("https://www.tiktok.com/@%s/live", userID), nil
}

func (t *tiktokClient) doRequest(ctx context.Context, endpointURL string, userID string) ([]byte, error) {
	params := url.Values{
		"aid":        {"1988"},
		"sourceType": {"54"},
		"staleTime":  {"600000"},
		"uniqueId":   {userID},
	}

	reqURL := fmt.Sprintf("%s?%s", endpointURL, params.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("error al construir solicitud: %w", err)
	}

	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:157.0) Gecko/20100101 Firefox/157.0")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Connection", "keep-alive")
	req.Header.Set("Referer", fmt.Sprintf("https://www.tiktok.com/@%s/live", userID))

	resp, err := t.httpClient.Do(req)

	if err != nil {
		return nil, fmt.Errorf("error en solicitud HTTP: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("error al leer respuesta: %w", err)
	}
	return body, nil
}

type Body struct {
	Data Data `json:"data"`
}

type Data struct {
	User User `json:"user"`
}

type LiveRoom struct {
	StreamData     string `json:"streamData"`
	HevcStreamData string `json:"hevcStreamData"`
}

type User struct {
	Status    int    `json:"status"`
	Nickname  string `json:"nickname"`
	Signature string `json:"signature"`
}

func ParseLiveStatus(data []byte, userID string) (platform.LiveStatus, error) {
	var b Body
	if err := json.Unmarshal(data, &b); err != nil {
		return platform.LiveStatus{}, fmt.Errorf("parsing error %s", err)
	}
	status := domain.LiveStateOffline // por defecto se asume offline
	if b.Data.User.Status == 2 {
		status = domain.LiveStateLive
	}
	return platform.LiveStatus{State: status}, nil
}
