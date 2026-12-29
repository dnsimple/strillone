package http_test

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/iotest"

	appServer "github.com/dnsimple/strillone/internal/http"
	"github.com/stretchr/testify/assert"
)

var server *appServer.Server

func TestMain(m *testing.M) {
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	server = appServer.NewServer("https://app.dnsimple.com", slack.URL)

	code := m.Run()
	slack.Close()
	os.Exit(code)
}

func TestRoot(t *testing.T) {
	request, _ := http.NewRequest("GET", "/", nil)
	response := httptest.NewRecorder()

	server.Root(response, request)

	if want := http.StatusOK; want != response.Code {
		t.Errorf("GET / expected HTTP %v, got %v", want, response.Code)
	}
	if want, got := "application/json", response.Header().Get("Content-Type"); want != got {
		t.Errorf("GET / expected Content-Type %v, got %v", want, got)
	}
}

func TestSlack(t *testing.T) {
	payload := `{"data": {"domain": {"id": 1, "name": "example.com", "state": "hosted", "token": "domain-token", "account_id": 1010, "auto_renew": false, "created_at": "2016-02-07T14:46:29.142Z", "expires_on": null, "updated_at": "2016-02-07T14:46:29.142Z", "unicode_name": "example.com", "private_whois": false, "registrant_id": null}}, "actor": {"id": "1", "entity": "user", "pretty": "example@example.com"}, "account": {"id": 1010, "display": "User", "identifier": "user"}, "name": "domain.create", "api_version": "v2", "request_identifier": "096bfc29-2bf0-40c6-991b-f03b1f8521f1"}`
	request, _ := http.NewRequest("POST", "/slack/1/-/-", strings.NewReader(payload))
	request.SetPathValue("slackAlpha", "1")
	request.SetPathValue("slackBeta", "-")
	request.SetPathValue("slackGamma", "-")
	response := httptest.NewRecorder()

	server.Slack(response, request)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, "[<https://app.dnsimple.com/a/1010/account|User>] example@example.com created the domain <https://app.dnsimple.com/a/1010/domains/example.com|example.com>\n", response.Body.String())
}

func TestSlackBodySize(t *testing.T) {
	const limit = 1 << 20
	payload := `{"data": {"domain": {"id": 1, "name": "example.com"}}, "actor": {"id": "1", "entity": "user", "pretty": "example@example.com"}, "account": {"id": 1010, "display": "User", "identifier": "user"}, "name": "domain.create", "api_version": "v2", "request_identifier": "096bfc29-2bf0-40c6-2222-f03b1f8521f1"}`

	tests := []struct {
		name string
		size int
		want int
	}{
		{"over the limit", limit + 1, http.StatusRequestEntityTooLarge},
		{"at the limit", limit, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := payload + strings.Repeat(" ", tt.size-len(payload))
			request := httptest.NewRequest("POST", "/slack/1/-/-", strings.NewReader(body))
			response := httptest.NewRecorder()

			server.ServeHTTP(response, request)

			assert.Equal(t, tt.want, response.Code)
		})
	}
}

func TestSlackErrorsHideTheCause(t *testing.T) {
	slack := httptest.NewServer(http.NotFoundHandler())
	slackURL := slack.URL
	slack.Close()

	payload := `{"data": {"domain": {"id": 1, "name": "example.com"}}, "actor": {"id": "1", "entity": "user", "pretty": "example@example.com"}, "account": {"id": 1010, "display": "User", "identifier": "user"}, "name": "domain.create", "api_version": "v2", "request_identifier": "096bfc29-2bf0-40c6-3333-f03b1f8521f1"}`

	tests := []struct {
		name     string
		body     io.Reader
		wantCode int
		wantBody string
		wantLog  string
	}{
		{"Slack is not reachable", strings.NewReader(payload), http.StatusInternalServerError, "failed to post webhook\n", "connection refused"},
		{"body is not readable", iotest.ErrReader(errors.New("read tcp 192.0.2.1:4000: i/o timeout")), http.StatusBadRequest, "failed to read body\n", "192.0.2.1:4000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			defaultLogger := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(defaultLogger) })

			request := httptest.NewRequest("POST", "/slack/1/2/3", tt.body)
			response := httptest.NewRecorder()

			appServer.NewServer("https://app.dnsimple.com", slackURL).ServeHTTP(response, request)

			assert.Equal(t, tt.wantCode, response.Code)
			assert.Equal(t, tt.wantBody, response.Body.String())
			assert.Contains(t, logs.String(), tt.wantLog)
		})
	}
}

func TestSlackTwice(t *testing.T) {
	payload := `{"data": {"domain": {"id": 1, "name": "example.com", "state": "hosted", "token": "domain-token", "account_id": 1010, "auto_renew": false, "created_at": "2016-02-07T14:46:29.142Z", "expires_on": null, "updated_at": "2016-02-07T14:46:29.142Z", "unicode_name": "example.com", "private_whois": false, "registrant_id": null}}, "actor": {"id": "1", "entity": "user", "pretty": "example@example.com"}, "account": {"id": 1010, "display": "User", "identifier": "user"}, "name": "domain.create", "api_version": "v2", "request_identifier": "096bfc29-2bf0-40c6-0000-f03b1f8521f1"}`
	request, _ := http.NewRequest("POST", "/slack/1/-/-", strings.NewReader(payload))
	request.SetPathValue("slackAlpha", "1")
	request.SetPathValue("slackBeta", "-")
	request.SetPathValue("slackGamma", "-")
	response := httptest.NewRecorder()

	server.Slack(response, request)

	if want := http.StatusOK; want != response.Code {
		t.Errorf("POST /slack expected HTTP %v, got %v", want, response.Code)
	}
	assert.Empty(t, response.Header().Get(appServer.HeaderProcessingStatus))

	requestDuplicate, _ := http.NewRequest("POST", "/slack/1/-/-", strings.NewReader(payload))
	requestDuplicate.SetPathValue("slackAlpha", "1")
	requestDuplicate.SetPathValue("slackBeta", "-")
	requestDuplicate.SetPathValue("slackGamma", "-")
	responseDuplicate := httptest.NewRecorder()

	server.Slack(responseDuplicate, requestDuplicate)

	assert.Equal(t, http.StatusOK, responseDuplicate.Code)
	assert.Equal(t, "skipped;already-processed", responseDuplicate.Header().Get(appServer.HeaderProcessingStatus))
}

func TestGetWebhookURLDoesNotExposeToken(t *testing.T) {
	logs := captureLogs(t)
	request := httptest.NewRequest("GET", "/slack/alpha-token/beta-token/gamma-token", nil)
	response := httptest.NewRecorder()

	server.ServeHTTP(response, request)

	assert.Equal(t, http.StatusMethodNotAllowed, response.Code)
	assertNoToken(t, response.Body.String(), logs.String())
}

func TestGetRootAndUnknownPath(t *testing.T) {
	for path, want := range map[string]int{
		"/":        http.StatusOK,
		"/unknown": http.StatusNotFound,
	} {
		response := httptest.NewRecorder()

		server.ServeHTTP(response, httptest.NewRequest("GET", path, nil))

		assert.Equal(t, want, response.Code, path)
	}
}

func TestSlackErrorDoesNotExposeToken(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "http://example.com:port"+r.URL.Path)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()

	tests := []struct {
		name     string
		slackURL string
		path     string
		wantLog  string
	}{
		{"connection refused", closed.URL, "/slack/alpha-token/beta-token/gamma-token", "connection refused"},
		{"malformed redirect", redirect.URL, "/slack/alpha-token/beta-token/gamma-token", "failed to post webhook"},
		{"malformed token", closed.URL, "/slack/alpha-token/beta-token/%25zzgamma-token", "failed to post webhook"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			payload := `{"data": {"domain": {"id": 1, "name": "example.com"}}, "actor": {"id": "1", "entity": "user", "pretty": "example@example.com"}, "account": {"id": 1010, "display": "User", "identifier": "user"}, "name": "domain.create", "api_version": "v2", "request_identifier": "096bfc29-2bf0-40c6-1111-f03b1f8521f1"}`
			request := httptest.NewRequest("POST", tt.path, strings.NewReader(payload))
			response := httptest.NewRecorder()

			appServer.NewServer("https://app.dnsimple.com", tt.slackURL).ServeHTTP(response, request)

			assert.Equal(t, http.StatusInternalServerError, response.Code)
			assert.Equal(t, "failed to post webhook\n", response.Body.String())
			assert.Contains(t, logs.String(), "Error sending to slack")
			assert.Contains(t, logs.String(), tt.wantLog)
			assertNoToken(t, response.Body.String(), logs.String())
		})
	}
}

// captureLogs sends the logs of all levels to the returned buffer until the test ends.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var logs bytes.Buffer
	defaultLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(defaultLogger) })

	return &logs
}

func assertNoToken(t *testing.T, outputs ...string) {
	t.Helper()

	for _, output := range outputs {
		for _, token := range []string{"alpha-token", "beta-token", "gamma-token", "%zz"} {
			assert.NotContains(t, output, token)
		}
	}
}
