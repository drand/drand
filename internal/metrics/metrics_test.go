package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/drand/drand/v2/common/testlogger"
)

// Note that the remote peer metrics are tested in TestMetricsForPeer in cli_test.go

func TestBuildTimestamp(t *testing.T) {
	buildTimestamp := "29/04/2021@20:23:35"

	reference, err := time.Parse(time.RFC3339, "2021-04-29T20:23:35Z")
	if err != nil {
		t.Fatalf("Error parsing reference time: %s", err)
	}
	expected := reference.Unix()

	actual := getBuildTimestamp(buildTimestamp)
	if actual != expected {
		t.Fatalf("Error converting build timestamp to number. Expected %v, actual %v", expected, actual)
	}
}

type fakeClient struct {
	dialed []string
}

func (c *fakeClient) GetMetrics(_ context.Context, addr string) (string, error) {
	c.dialed = append(c.dialed, addr)
	return "peer_metric 1\n", nil
}

func TestRemotePeerHandler(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantDialed bool
	}{
		{name: "group member", path: "/peer/node1.example.com:443/metrics", wantStatus: http.StatusOK, wantDialed: true},
		{name: "unknown address", path: "/peer/127.0.0.1:5432/metrics", wantStatus: http.StatusNotFound},
		{name: "empty address", path: "/peer/", wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cli := &fakeClient{}
			isPeer := func(addr string) bool { return addr == "node1.example.com:443" }
			h := newRemotePeerHandler(testlogger.New(t), cli, isPeer)

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, http.NoBody))

			if rec.Code != tt.wantStatus {
				t.Errorf("GET %s: status = %d, want %d", tt.path, rec.Code, tt.wantStatus)
			}
			if dialed := len(cli.dialed) > 0; dialed != tt.wantDialed {
				t.Errorf("GET %s: dialed %v, want dialed = %v", tt.path, cli.dialed, tt.wantDialed)
			}
		})
	}
}
