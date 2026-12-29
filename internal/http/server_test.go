package http_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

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

func TestSlackConnectionErrorDoesNotExposeToken(t *testing.T) {
	slack := httptest.NewServer(http.NotFoundHandler())
	slackURL := slack.URL
	slack.Close()

	var logs bytes.Buffer
	defaultLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(defaultLogger) })

	payload := `{"data": {"domain": {"id": 1, "name": "example.com"}}, "actor": {"id": "1", "entity": "user", "pretty": "example@example.com"}, "account": {"id": 1010, "display": "User", "identifier": "user"}, "name": "domain.create", "api_version": "v2", "request_identifier": "096bfc29-2bf0-40c6-1111-f03b1f8521f1"}`
	request := httptest.NewRequest("POST", "/slack/alpha-token/beta-token/gamma-token", strings.NewReader(payload))
	response := httptest.NewRecorder()

	appServer.NewServer("https://app.dnsimple.com", slackURL).ServeHTTP(response, request)

	assert.Equal(t, http.StatusInternalServerError, response.Code)
	assert.Contains(t, response.Body.String(), "failed to post webhook")
	assert.Contains(t, logs.String(), "Error sending to slack")
	for _, token := range []string{"alpha-token", "beta-token", "gamma-token"} {
		assert.NotContains(t, response.Body.String(), token)
		assert.NotContains(t, logs.String(), token)
	}
}
