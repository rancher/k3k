package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/virtual-kubelet/virtual-kubelet/node/nodeutil"
	"k8s.io/apiserver/pkg/authentication/authenticator"
	"k8s.io/apiserver/pkg/authorization/authorizer"
	"k8s.io/apiserver/pkg/authorization/authorizerfactory"
)

// denyAuth rejects every request as unauthenticated
type denyAuth struct {
	authorizer.Authorizer
	nodeutil.NodeRequestAttr
}

func newDenyAuth() denyAuth {
	return denyAuth{Authorizer: authorizerfactory.NewAlwaysDenyAuthorizer()}
}

func (denyAuth) AuthenticateRequest(*http.Request) (*authenticator.Response, bool, error) {
	return nil, false, nil
}

// Test_KubeletHandler checks that only /readyz is served without authentication (it's used by the
// pod readiness probe), and that every other path goes through the auth to the provider routes
func Test_KubeletHandler(t *testing.T) {
	stub := func(body string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(body))
		})
	}

	tests := []struct {
		name         string
		auth         nodeutil.Auth
		method       string
		path         string
		expectStatus int
		expectBody   string
	}{
		{
			name:         "readyz is served without authentication",
			auth:         newDenyAuth(),
			method:       http.MethodGet,
			path:         "/readyz",
			expectStatus: http.StatusOK,
			expectBody:   "ready",
		},
		{
			name:         "running pods requires authentication",
			auth:         newDenyAuth(),
			method:       http.MethodGet,
			path:         "/runningpods/",
			expectStatus: http.StatusUnauthorized,
		},
		{
			name:         "container logs requires authentication",
			auth:         newDenyAuth(),
			method:       http.MethodGet,
			path:         "/containerLogs/ns/pod/container",
			expectStatus: http.StatusUnauthorized,
		},
		{
			name:         "exec requires authentication",
			auth:         newDenyAuth(),
			method:       http.MethodPost,
			path:         "/exec/ns/pod/container",
			expectStatus: http.StatusUnauthorized,
		},
		{
			name:         "stats requires authentication",
			auth:         newDenyAuth(),
			method:       http.MethodGet,
			path:         "/stats/summary",
			expectStatus: http.StatusUnauthorized,
		},
		{
			name:         "authorized request reaches the provider routes",
			auth:         nodeutil.NoAuth(),
			method:       http.MethodGet,
			path:         "/runningpods/",
			expectStatus: http.StatusOK,
			expectBody:   "routes",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := kubeletHandler(tt.auth, stub("routes"), stub("ready"))

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))

			assert.Equal(t, tt.expectStatus, rec.Code)

			if tt.expectBody != "" {
				assert.Equal(t, tt.expectBody, rec.Body.String())
			}
		})
	}
}
