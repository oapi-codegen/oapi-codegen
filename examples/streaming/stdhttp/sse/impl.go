package sse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

type Server struct {
	httpServer *http.Server
}

func NewServer(port string) *Server {
	s := &Server{}
	strictHandler := NewStrictHandler(s, nil)
	handler := Handler(strictHandler)
	s.httpServer = &http.Server{
		Handler: handler,
		Addr:    ":" + port,
	}
	return s
}
func (s Server) Run(ctx context.Context) error {
	go func() {
		<-ctx.Done()
		slog.Warn("context cancelled, shutting down")
		ctxTimeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := s.httpServer.Shutdown(ctxTimeout)
		cancel()
		if err != nil {
			slog.Error("httpServer.Shutdown() error", "error", err)
		}
	}()

	err := s.httpServer.ListenAndServe()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("httpServer.ListenAndServe() error: %w", err)
	}
	return nil
}

type SObject struct {
	Time     time.Time `json:"time"`
	Sequence int       `json:"sequence"`
}

// GetStream handles GET / and will stream a JSON object every second.
func (Server) GetStream(ctx context.Context, _ GetStreamRequestObject) (GetStreamResponseObject, error) {
	// The response could also be a GetStream200ApplicationjsonlResponse, whose
	// Body is an io.Reader that the strict server copies to the client. This
	// one writes straight to the response instead, so it sees its own write
	// errors, and decides when each line goes out to the client.
	return GetStream200ApplicationjsonlWriterResponse{
		// The strict server calls Body once it has sent the status and the headers.
		Body: func(w http.ResponseWriter) error {
			response := http.NewResponseController(w)
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for seq := 1; ; seq++ {
				select {
				case <-ctx.Done():
					slog.Info("request context done, closing stream")
					return nil
				case <-ticker.C:
					// An error here is passed to ResponseAbortedHandlerFunc,
					// which aborts the response unless it is set to do otherwise.
					if _, err := w.Write(append(getContent(seq), '\n')); err != nil {
						return err
					}
					if err := response.Flush(); err != nil {
						return err
					}
				}
			}
		},
	}, nil
}

func getContent(seq int) []byte {
	streamObject := SObject{
		Time:     time.Now(),
		Sequence: seq,
	}
	bytes, _ := json.Marshal(streamObject)
	return bytes
}
