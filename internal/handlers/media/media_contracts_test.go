package media

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"niner/proxy/internal/db"
	"niner/proxy/internal/providers"
)

func TestMediaContracts_ClientCancellationAbortsUpstream(t *testing.T) {
	upstreamHit, upstreamCanceled := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		close(upstreamHit)
		<-r.Context().Done()
		close(upstreamCanceled)
	}))
	defer upstream.Close()

	origCfg := providers.KnownProviders["openai"]
	testCfg := origCfg
	testCfg.BaseURL = upstream.URL
	providers.KnownProviders["openai"] = testCfg
	defer func() { providers.KnownProviders["openai"] = origCfg }()

	d, cleanup := setupMultimodalTestDB(t)
	defer cleanup()
	repo := db.NewRepo(d)
	_ = repo.CreateProviderConnection(context.Background(), "conn-stt", "openai", "apikey", "STT Test", "sk-test")
	handler := newTestMediaHandler(repo)

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequestWithContext(ctx, "POST", "/v1/audio/transcriptions", strings.NewReader(`{"model":"whisper-1"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	go func() {
		<-upstreamHit
		cancel()
	}()

	// The handler must run concurrently with the bound. An earlier draft called
	// it synchronously and then waited, so the 2s arm could only be reached
	// after the handler returned: severing the client context from the upstream
	// request made the handler stall until the transport's 120s header timeout
	// and the test still passed, because by then the upstream socket closed for
	// an unrelated reason. Only a concurrent wait can tell the two apart.
	done := make(chan struct{})
	go func() {
		defer close(done)
		handler.HandleAudioTranscriptions(rec, req)
	}()

	select {
	case <-upstreamCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("client cancellation did not abort upstream socket within 2s")
	}
	<-done
}
