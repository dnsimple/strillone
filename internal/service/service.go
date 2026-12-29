package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/dnsimple/dnsimple-go/v9/dnsimple/webhook"
	"github.com/slack-go/slack"
)

// slackClient has a timeout below the WriteTimeout of the server, so that the
// handler can always answer.
var slackClient = &http.Client{Timeout: 10 * time.Second}

// MessagingService represents a service where the event is published.
// Some examples are Slack, HipChat, and Campfire.
type MessagingService interface {
	FormatLink(name, url string) string
	PostEvent(event *webhook.Event) (string, error)
}

// SlackService represents the Slack message service.
type SlackService struct {
	Token       string
	DNSimpleURL string
	SlackURL    string
}

// FormatLink implements MessagingService
func (s *SlackService) FormatLink(name, url string) string {
	return fmt.Sprintf("<%s|%s>", url, name)
}

// FormatMessage implements MessagingService
func (s *SlackService) FormatMessage(message string) string {
	return message
}

// IsClientError reports whether the Slack webhook configuration causes err.
func IsClientError(err error) bool {
	var rateLimitedErr *slack.RateLimitedError
	if errors.As(err, &rateLimitedErr) {
		return true
	}

	var statusCodeErr slack.StatusCodeError
	if errors.As(err, &statusCodeErr) {
		return statusCodeErr.Code >= 400 && statusCodeErr.Code < 500
	}

	return false
}

// PostEvent implements MessagingService
func (s *SlackService) PostEvent(event *webhook.Event) (string, error) {
	logger := slog.With("request_id", eventRequestID(event))
	text := Message(s, event, s.DNSimpleURL)

	// Send the webhook to Logs
	logger.Info("Event received", "text", text)

	// Don't send to Slack
	if s.Token[0] == '-' {
		return "", nil
	}

	slackWebhookURL := fmt.Sprintf("%s/%s", s.SlackURL, s.Token)
	logger.Info("Sending event to slack")

	attachment := slack.Attachment{
		Color:         "good",
		Fallback:      text,
		AuthorName:    "DNSimple",
		AuthorSubname: "Strillone",
		AuthorLink:    "https://github.com/dnsimple/strillone",
		AuthorIcon:    "https://cdn.dnsimple.com/assets/strillone/icon128.png",
		Title:         event.Name,
		Text:          text,
		Ts:            json.Number(strconv.FormatInt(time.Now().Unix(), 10)),
	}
	msg := slack.WebhookMessage{
		Attachments: []slack.Attachment{attachment},
	}

	err := slack.PostWebhookCustomHTTP(slackWebhookURL, slackClient, &msg)
	if err != nil {
		return "", redactURL(err)
	}

	return text, nil
}

// redactURL returns an error that does not contain the request URL, because the
// URL contains the Slack token. The cause can also contain the URL, for example
// after an incorrect redirect. Thus only causes without a URL stay in the error.
func redactURL(err error) error {
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		return err
	}

	var opErr *net.OpError
	switch {
	case errors.As(urlErr.Err, &opErr):
		return fmt.Errorf("failed to post webhook: %w", opErr)
	case urlErr.Timeout():
		return errors.New("failed to post webhook: timeout")
	default:
		return errors.New("failed to post webhook")
	}
}
