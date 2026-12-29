package http

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/dnsimple/dnsimple-go/v9/dnsimple/webhook"
	"github.com/dnsimple/strillone/internal/logging"
	"github.com/dnsimple/strillone/internal/service"
	"github.com/dnsimple/strillone/internal/version"
	"github.com/wunderlist/ttlcache"
)

const (
	cacheTTL               = 300
	maxBodySize            = 1 << 20 // 1 MiB, far above any DNSimple event.
	HeaderProcessingStatus = "X-Processing-Status"
)

// Server represents a front-end web server.
type Server struct {
	mux          *http.ServeMux
	webhookCache *ttlcache.Cache
	dnsimpleURL  string
	slackURL     string
}

// NewServer returns a new front-end web server that handles HTTP requests for the app.
func NewServer(dnsimpleURL, slackURL string) *Server {
	cache := ttlcache.NewCache(cacheTTL * time.Second)

	mux := http.NewServeMux()
	server := &Server{
		mux:          mux,
		webhookCache: cache,
		dnsimpleURL:  dnsimpleURL,
		slackURL:     slackURL,
	}

	// Match only the root path, because the path of a webhook URL contains the Slack token.
	mux.Handle("GET /{$}", http.HandlerFunc(server.Root))
	mux.Handle("POST /slack/{slackAlpha}/{slackBeta}/{slackGamma}", http.HandlerFunc(server.Slack))
	return server
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// Root is the handler for the HTTP requests to /.
// It returns a simple uptime message useful for monitoring. Fly's health check
// calls it every 30 seconds, so requests are logged at debug level only.
func (s *Server) Root(w http.ResponseWriter, r *http.Request) {
	slog.Debug("Received request", "http_method", r.Method, "http_url", r.URL.RequestURI())
	w.Header().Set("Content-type", "application/json")

	fmt.Fprintf(w, `{"ping":"%v","what":"%s"}`, time.Now().Unix(), version.Program)
}

// Slack handles a request to publish a webhook to a Slack channel.
func (s *Server) Slack(w http.ResponseWriter, r *http.Request) {
	// The URL path contains the Slack token.
	slog.Info("Received request", "http_method", r.Method)

	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodySize))
	if err != nil {
		status := http.StatusBadRequest
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			status = http.StatusRequestEntityTooLarge
		}
		http.Error(w, "failed to read body", status)
		slog.Warn("Error reading body", logging.Err(err))
		return
	}

	event, err := webhook.ParseEvent(data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		slog.Warn("Error parsing event", logging.Err(err))
		return
	}

	logger := slog.With("request_id", event.RequestID)

	// Check if the event was already processed
	_, cacheExists := s.webhookCache.Get(event.RequestID)
	if cacheExists {
		logger.Info("Skipping event, already processed")
		w.Header().Set(HeaderProcessingStatus, "skipped;already-processed")
		w.WriteHeader(http.StatusOK)
		return
	}

	slackAlpha := r.PathValue("slackAlpha")
	slackBeta := r.PathValue("slackBeta")
	slackGamma := r.PathValue("slackGamma")
	slackToken := fmt.Sprintf("%s/%s/%s", slackAlpha, slackBeta, slackGamma)

	slackService := &service.SlackService{Token: slackToken, DNSimpleURL: s.dnsimpleURL, SlackURL: s.slackURL}
	text, err := slackService.PostEvent(event)
	if err != nil {
		// The cause can have internal addresses: it goes only to the logs.
		http.Error(w, "failed to post webhook", http.StatusInternalServerError)
		level := slog.LevelError
		if service.IsClientError(err) {
			level = slog.LevelWarn
		}
		logger.Log(r.Context(), level, "Error sending to slack", logging.Err(err))
		return
	}

	s.webhookCache.Set(event.RequestID, "1")

	fmt.Fprintln(w, text)
}
