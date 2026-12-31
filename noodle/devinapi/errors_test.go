package devinapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHTTPErrorClassification(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		retryable bool
	}{
		{name: "rate limited", status: http.StatusTooManyRequests, retryable: true},
		{name: "internal server error", status: http.StatusInternalServerError, retryable: true},
		{name: "service unavailable", status: http.StatusServiceUnavailable, retryable: true},
		{name: "bad request", status: http.StatusBadRequest, retryable: false},
		{name: "unauthorized", status: http.StatusUnauthorized, retryable: false},
		{name: "forbidden", status: http.StatusForbidden, retryable: false},
		{name: "not found", status: http.StatusNotFound, retryable: false},
		{name: "gone", status: http.StatusGone, retryable: false},
		{name: "conflict", status: http.StatusConflict, retryable: false},
		{name: "unprocessable", status: http.StatusUnprocessableEntity, retryable: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeJSON(t, w, tt.status, `{
					"type": "about:blank",
					"title": "request rejected",
					"detail": "the request did not satisfy the api",
					"status": `+fmt.Sprint(tt.status)+`,
					"error_code": "test_error",
					"errors": [{"field": "prompt", "message": "invalid"}],
					"instance": "/v3/organizations/org-test/sessions/devin-123"
				}`)
			}))
			defer server.Close()

			_, err := client.GetSession(context.Background(), "devin-123")
			if err == nil {
				t.Fatalf("GetSession() succeeded for status %d", tt.status)
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("error type = %T, want *APIError", err)
			}
			if apiErr.StatusCode != tt.status {
				t.Errorf("StatusCode = %d, want %d", apiErr.StatusCode, tt.status)
			}
			if apiErr.Retryable != tt.retryable {
				t.Errorf("Retryable = %v, want %v", apiErr.Retryable, tt.retryable)
			}
			if IsRetryable(err) != tt.retryable {
				t.Errorf("IsRetryable(err) = %v, want %v", IsRetryable(err), tt.retryable)
			}
			if apiErr.Title != "request rejected" || apiErr.Detail != "the request did not satisfy the api" {
				t.Errorf("problem detail = %q/%q, unexpected", apiErr.Title, apiErr.Detail)
			}
			if apiErr.ErrorCode != "test_error" || apiErr.Instance == "" || len(apiErr.Errors) != 1 {
				t.Errorf("APIError metadata not captured: %#v", apiErr)
			}
			if strings.Contains(err.Error(), testToken) {
				t.Errorf("error contains token: %q", err)
			}
		})
	}
}

func TestRetryAfterCaptured(t *testing.T) {
	t.Run("seconds", func(t *testing.T) {
		client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "17")
			writeJSON(t, w, http.StatusTooManyRequests, `{"title":"rate limited","status":429}`)
		}))
		defer server.Close()

		_, err := client.GetSession(context.Background(), "devin-123")
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("error type = %T, want *APIError", err)
		}
		if apiErr.RetryAfter != 17*time.Second {
			t.Errorf("RetryAfter = %v, want 17s", apiErr.RetryAfter)
		}
	})

	t.Run("http date", func(t *testing.T) {
		client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", time.Now().Add(3*time.Second).UTC().Format(http.TimeFormat))
			writeJSON(t, w, http.StatusTooManyRequests, `{"title":"rate limited","status":429}`)
		}))
		defer server.Close()

		_, err := client.GetSession(context.Background(), "devin-123")
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("error type = %T, want *APIError", err)
		}
		if apiErr.RetryAfter <= 0 || apiErr.RetryAfter > 3*time.Second {
			t.Errorf("RetryAfter = %v, want positive duration no more than 3s", apiErr.RetryAfter)
		}
	})

	t.Run("invalid", func(t *testing.T) {
		client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "not-a-time")
			writeJSON(t, w, http.StatusTooManyRequests, `{"title":"rate limited","status":429}`)
		}))
		defer server.Close()

		_, err := client.GetSession(context.Background(), "devin-123")
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("error type = %T, want *APIError", err)
		}
		if apiErr.RetryAfter != 0 {
			t.Errorf("RetryAfter = %v, want zero for invalid header", apiErr.RetryAfter)
		}
	})
}

func TestMalformedErrorBodies(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "plain text", body: "not-json"},
		{name: "wrong json shape", body: `{"detail": 123}`},
		{name: "empty", body: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeJSON(t, w, http.StatusInternalServerError, tt.body)
			}))
			defer server.Close()

			_, err := client.GetSession(context.Background(), "devin-123")
			if err == nil {
				t.Fatal("GetSession() succeeded for error status")
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("error type = %T, want *APIError", err)
			}
			if apiErr.StatusCode != http.StatusInternalServerError {
				t.Errorf("StatusCode = %d, want 500", apiErr.StatusCode)
			}
			if !apiErr.Retryable {
				t.Error("Retryable = false, want true for 500")
			}
			if tt.body == "not-json" && strings.Contains(err.Error(), tt.body) {
				t.Errorf("error copied malformed response body verbatim: %q", err)
			}
			if !strings.Contains(apiErr.Detail, "not valid problem JSON") {
				t.Errorf("Detail = %q, want malformed problem failure", apiErr.Detail)
			}
		})
	}
}

func TestErrorRedactsTokenInProblemBody(t *testing.T) {
	client, server := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusBadRequest, fmt.Sprintf(`{
			"title": "bad token use %s",
			"detail": "the token %s was echoed",
			"status": 400,
			"errors": [{"message": "nested %s", "items": ["%s"]}]
		}`, testToken, testToken, testToken, testToken))
	}))
	defer server.Close()

	_, err := client.GetSession(context.Background(), "devin-123")
	if err == nil {
		t.Fatal("GetSession() succeeded for error status")
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error string contains token: %q", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T, want *APIError", err)
	}
	serialized := fmt.Sprintf("%#v %#v %#v %#v", apiErr.Title, apiErr.Detail, apiErr.Errors, apiErr)
	if strings.Contains(serialized, testToken) {
		t.Errorf("APIError representation contains token: %q", serialized)
	}
	if !strings.Contains(apiErr.Detail, redactedToken) {
		t.Errorf("Detail = %q, want redacted token marker", apiErr.Detail)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestNetworkErrorClassifiedRetryable(t *testing.T) {
	dialErr := errors.New("dial failed using " + testToken)
	httpClient := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return nil, dialErr
	})}
	client, err := NewClient(Config{
		Token:      testToken,
		OrgID:      "org-test",
		BaseURL:    "https://api.devin.ai",
		HTTPClient: httpClient,
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	_, err = client.GetSession(context.Background(), "devin-123")
	if err == nil {
		t.Fatal("GetSession() succeeded despite transport failure")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T, want *APIError", err)
	}
	if apiErr.StatusCode != 0 {
		t.Errorf("StatusCode = %d, want zero for network failure", apiErr.StatusCode)
	}
	if !apiErr.Retryable || !IsRetryable(err) {
		t.Errorf("network failure Retryable = %v, IsRetryable = %v, want true", apiErr.Retryable, IsRetryable(err))
	}
	if !errors.Is(err, dialErr) {
		t.Errorf("network failure does not unwrap to transport error: %v", err)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("network error string contains token: %q", err)
	}
	if representation := fmt.Sprintf("%#v", apiErr); strings.Contains(representation, testToken) {
		t.Errorf("network APIError representation contains token: %q", representation)
	}
}

func TestParseRetryAfterEdges(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{name: "empty", value: "", want: 0},
		{name: "zero", value: "0", want: 0},
		{name: "negative", value: "-2", want: 0},
		{name: "seconds with whitespace", value: " 4 ", want: 4 * time.Second},
		{name: "invalid", value: "tomorrow", want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseRetryAfter(tt.value); got != tt.want {
				t.Errorf("parseRetryAfter(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestIsRetryableWithNonAPIError(t *testing.T) {
	if IsRetryable(errors.New("other failure")) {
		t.Error("IsRetryable(non-API error) = true, want false")
	}
	if IsRetryable(nil) {
		t.Error("IsRetryable(nil) = true, want false")
	}
}
