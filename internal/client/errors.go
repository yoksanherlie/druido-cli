package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type ServerErrorCode string

const (
	CodeNotFound            ServerErrorCode = "not_found"
	CodeSandboxNotFound     ServerErrorCode = "sandbox_not_found"
	CodeInvalidArgument     ServerErrorCode = "invalid_argument"
	CodeUnauthorized        ServerErrorCode = "unauthorized"
	CodeConflict            ServerErrorCode = "conflict"
	CodeUnsupported         ServerErrorCode = "unsupported"
	CodeTimeout             ServerErrorCode = "timeout"
	CodeCommandTimeout      ServerErrorCode = "command_timeout"
	CodeTemplateUnavailable ServerErrorCode = "template_unavailable"
	CodeProviderError       ServerErrorCode = "provider_error"
	CodeNoCandidates        ServerErrorCode = "no_candidates"
	CodeInternal            ServerErrorCode = "internal"
	CodeCanceled            ServerErrorCode = "canceled"
)

// AllServerErrorCodes is verified against spec/openapi.yaml by spec_check_test.go.
var AllServerErrorCodes = []ServerErrorCode{
	CodeNotFound,
	CodeSandboxNotFound,
	CodeInvalidArgument,
	CodeUnauthorized,
	CodeConflict,
	CodeUnsupported,
	CodeTimeout,
	CodeCommandTimeout,
	CodeTemplateUnavailable,
	CodeProviderError,
	CodeNoCandidates,
	CodeInternal,
	CodeCanceled,
}

type apiErrorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Class   string `json:"class"`
	} `json:"error"`
}

// APIError represents an error returned by the Druido server or SDK transport.
type APIError struct {
	Code       string `json:"code,omitempty"`
	Message    string `json:"message"`
	Class      string `json:"class,omitempty"`
	StatusCode int    `json:"status_code,omitempty"`
	RequestID  string `json:"request_id,omitempty"`
	Err        error  `json:"-"`
}

func (e *APIError) Error() string {
	var b strings.Builder
	if e.Code != "" {
		b.WriteString(e.Code)
		b.WriteString(": ")
	}
	b.WriteString(e.Message)
	if e.RequestID != "" {
		fmt.Fprintf(&b, " (request_id=%s)", e.RequestID)
	}
	return b.String()
}

func (e *APIError) Unwrap() error {
	return e.Err
}

// IsSandboxNotFound reports whether err is a 404 sandbox_not_found error.
func IsSandboxNotFound(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == string(CodeSandboxNotFound) ||
		(apiErr.StatusCode == http.StatusNotFound && apiErr.Code == "")
}

func errorFromBody(statusCode int, statusText, requestID string, body []byte) *APIError {
	var env apiErrorEnvelope
	if len(body) > 0 && json.Unmarshal(body, &env) == nil && (env.Error.Code != "" || env.Error.Message != "") {
		msg := env.Error.Message
		if msg == "" {
			msg = fmt.Sprintf("request failed with HTTP %d", statusCode)
		}
		return &APIError{
			Code:       env.Error.Code,
			Message:    msg,
			Class:      env.Error.Class,
			StatusCode: statusCode,
			RequestID:  requestID,
		}
	}

	msg := strings.TrimSpace(string(body))
	if len(msg) > 500 {
		msg = msg[:500]
	}
	if msg == "" {
		if statusText != "" {
			msg = statusText
		} else if statusCode > 0 {
			msg = fmt.Sprintf("request failed with HTTP %d", statusCode)
		} else {
			msg = "request failed"
		}
	}
	return &APIError{
		Message:    msg,
		StatusCode: statusCode,
		RequestID:  requestID,
	}
}
