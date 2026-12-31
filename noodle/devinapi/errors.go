package devinapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const redactedToken = "<redacted>"

// APIError is a classified Devin API or transport failure. StatusCode is the
// HTTP response status, or zero for a network-level failure. Retryable is true
// for 429, 5xx, and network failures; other HTTP failures are terminal.
type APIError struct {
	StatusCode int
	Title      string
	Detail     string
	Type       string
	ErrorCode  string
	Instance   string
	Errors     []map[string]any
	Retryable  bool
	RetryAfter time.Duration

	cause error
}

// Error returns a concise error description. Response bodies are never copied
// verbatim, and any accidental occurrence of the configured bearer token is
// redacted before the error is constructed.
func (e *APIError) Error() string {
	if e == nil {
		return "devin api request failed"
	}
	if e.StatusCode != 0 {
		message := fmt.Sprintf("devin api request failed: status %d", e.StatusCode)
		if e.Title != "" {
			message += ": " + e.Title
		}
		if e.Detail != "" && e.Detail != e.Title {
			message += ": " + e.Detail
		}
		return message
	}
	if e.cause != nil {
		return "devin api network request failed: " + e.cause.Error()
	}
	if e.Detail != "" {
		return "devin api request failed: " + e.Detail
	}
	return "devin api request failed"
}

// Unwrap returns the underlying transport error for network failures.
func (e *APIError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// IsRetryable reports whether err contains an APIError classified as retryable.
func IsRetryable(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Retryable
}

type problemDetail struct {
	Detail    string           `json:"detail"`
	ErrorCode string           `json:"error_code"`
	Errors    []map[string]any `json:"errors"`
	Instance  string           `json:"instance"`
	Status    int              `json:"status"`
	Title     string           `json:"title"`
	Type      string           `json:"type"`
}

func newHTTPAPIError(statusCode int, retryAfterHeader string, body []byte, token string) *APIError {
	apiErr := &APIError{
		StatusCode: statusCode,
		Retryable:  isRetryableStatus(statusCode),
		RetryAfter: parseRetryAfter(retryAfterHeader),
	}

	var problem problemDetail
	if len(bytes.TrimSpace(body)) > 0 && json.Unmarshal(body, &problem) == nil {
		apiErr.Title = redactString(problem.Title, token)
		apiErr.Detail = redactString(problem.Detail, token)
		apiErr.Type = redactString(problem.Type, token)
		apiErr.ErrorCode = redactString(problem.ErrorCode, token)
		apiErr.Instance = redactString(problem.Instance, token)
		apiErr.Errors = redactProblemErrors(problem.Errors, token)
	} else {
		apiErr.Title = http.StatusText(statusCode)
		apiErr.Detail = "error response body was not valid problem JSON"
	}
	if apiErr.Title == "" {
		apiErr.Title = http.StatusText(statusCode)
	}
	return apiErr
}

func newNetworkAPIError(err error, token string) *APIError {
	return &APIError{
		Detail:    "network request failed",
		Retryable: true,
		cause: redactedCause{
			message: redactString(err.Error(), token),
			cause:   err,
		},
	}
}

// redactedCause preserves the transport error unwrap chain while ensuring the
// message exposed through APIError does not echo the configured bearer token.
type redactedCause struct {
	message string
	cause   error
}

func (e redactedCause) Error() string {
	return e.message
}

func (e redactedCause) Unwrap() error {
	return e.cause
}

func (e redactedCause) String() string {
	return e.message
}

func (e redactedCause) GoString() string {
	return e.message
}

func isRetryableStatus(statusCode int) bool {
	return statusCode == http.StatusTooManyRequests || (statusCode >= 500 && statusCode <= 599)
}

func parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds <= 0 || seconds > math.MaxInt64/int64(time.Second) {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		if delay := time.Until(at); delay > 0 {
			return delay
		}
	}
	return 0
}

func redactString(value string, token string) string {
	if token == "" || value == "" {
		return value
	}
	return strings.ReplaceAll(value, token, redactedToken)
}

func redactProblemErrors(values []map[string]any, token string) []map[string]any {
	if values == nil {
		return nil
	}
	redacted := make([]map[string]any, len(values))
	for i, value := range values {
		if converted, ok := redactValue(value, token).(map[string]any); ok {
			redacted[i] = converted
		}
	}
	return redacted
}

func redactValue(value any, token string) any {
	switch typed := value.(type) {
	case string:
		return redactString(typed, token)
	case []any:
		redacted := make([]any, len(typed))
		for i, item := range typed {
			redacted[i] = redactValue(item, token)
		}
		return redacted
	case map[string]any:
		redacted := make(map[string]any, len(typed))
		for key, item := range typed {
			redacted[redactString(key, token)] = redactValue(item, token)
		}
		return redacted
	default:
		return value
	}
}
