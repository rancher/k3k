package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/virtual-kubelet/virtual-kubelet/node/api"
)

func Test_ignoreStderrWithTTY(t *testing.T) {
	tests := []struct {
		name      string
		target    string
		wantQuery string
	}{
		{
			name:      "exec with tty and stderr",
			target:    "/exec/ns/pod/container?command=sh&command=-c&input=1&output=1&error=1&tty=1",
			wantQuery: "command=sh&command=-c&input=1&output=1&tty=1",
		},
		{
			name:      "attach with tty and stderr",
			target:    "/attach/ns/pod/container?input=1&output=1&error=1&tty=1",
			wantQuery: "input=1&output=1&tty=1",
		},
		{
			name:      "exec with stderr and without tty",
			target:    "/exec/ns/pod/container?command=sh&output=1&error=1",
			wantQuery: "command=sh&output=1&error=1",
		},
		{
			name:      "not an exec or attach request",
			target:    "/containerLogs/ns/pod/container?error=1&tty=1",
			wantQuery: "error=1&tty=1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotQuery string

			handler := ignoreStderrWithTTY(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				gotQuery = r.URL.RawQuery
			}))

			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, tt.target, nil))

			assert.Equal(t, tt.wantQuery, gotQuery)
		})
	}
}

// Test_ignoreStderrWithTTY_podHandler sends to the virtual-kubelet handlers the request that the
// API server makes when a client asks for a TTY and stderr.
func Test_ignoreStderrWithTTY_podHandler(t *testing.T) {
	podHandler := api.PodHandler(api.PodHandlerConfig{
		RunInContainer: func(context.Context, string, string, string, []string, api.AttachIO) error {
			return nil
		},
		StreamCreationTimeout: time.Second,
	}, false)

	tests := []struct {
		name       string
		handler    http.Handler
		wantStatus int
	}{
		// if this one fails virtual-kubelet accepts these requests, and the wrapper can be removed
		{name: "without the wrapper", handler: podHandler, wantStatus: http.StatusBadRequest},
		{name: "with the wrapper", handler: ignoreStderrWithTTY(podHandler), wantStatus: http.StatusSwitchingProtocols},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			defer srv.Close()

			target := srv.URL + "/exec/ns/pod/container?command=sh&input=1&output=1&error=1&tty=1"

			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, target, nil)
			require.NoError(t, err)

			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "SPDY/3.1")
			req.Header.Set("X-Stream-Protocol-Version", "v4.channel.k8s.io")

			resp, err := srv.Client().Do(req)
			require.NoError(t, err)

			assert.Equal(t, tt.wantStatus, resp.StatusCode)
			assert.NoError(t, resp.Body.Close())
		})
	}
}
