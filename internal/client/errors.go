package client

import (
	"encoding/json"
	"fmt"
	"strings"
)

type ServerErrorCode string

const (
	CodeNotFound             ServerErrorCode = "not_found"
	CodeSandboxNotFound      ServerErrorCode = "sandbox_not_found"
	CodeInvalidArgument      ServerErrorCode = "invalid_argument"
	CodeUnauthorized         ServerErrorCode = "unauthorized"
	CodeConflict             ServerErrorCode = "conflict"
	CodeUnsupported          ServerErrorCode = "unsupported"
	CodeTimeout              ServerErrorCode = "timeout"
	CodeCommandTimeout       ServerErrorCode = "command_timeout"
	CodeTemplateUnavailable  ServerErrorCode = "template_unavailable"
	CodeProviderError        ServerErrorCode = "provider_error"
	CodeNoCandidates         ServerErrorCode = "no_candidates"
	CodeVolumeNotFound       ServerErrorCode = "volume_not_found"
	CodeVolumeAttached       ServerErrorCode = "volume_attached"
	CodeVolumeDirty          ServerErrorCode = "volume_dirty"
	CodeComputeLostRecovered ServerErrorCode = "compute_lost_recovered"
	CodeMountFailed          ServerErrorCode = "mount_failed"
	CodeInternal             ServerErrorCode = "internal"
	CodeCanceled             ServerErrorCode = "canceled"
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
	CodeVolumeNotFound,
	CodeVolumeAttached,
	CodeVolumeDirty,
	CodeComputeLostRecovered,
	CodeMountFailed,
	CodeInternal,
	CodeCanceled,
}

type apiErrorEnvelope struct {
	Error struct {
		Code     string           `json:"code"`
		Message  string           `json:"message"`
		Class    string           `json:"class"`
		Recovery *RecoveryDetails `json:"recovery,omitempty"`
	} `json:"error"`
}

// APIError represents an error returned by the Druido server or SDK transport.
type APIError struct {
	Code       string           `json:"code,omitempty"`
	Message    string           `json:"message"`
	Class      string           `json:"class,omitempty"`
	StatusCode int              `json:"status_code,omitempty"`
	RequestID  string           `json:"request_id,omitempty"`
	Recovery   *RecoveryDetails `json:"recovery,omitempty"`
	Err        error            `json:"-"`
}

func (e *APIError) Error() string {
	var b strings.Builder
	if e.Code != "" {
		b.WriteString(e.Code)
		b.WriteString(": ")
	}
	b.WriteString(e.Message)
	if e.Recovery != nil {
		fmt.Fprintf(&b, " (recovered=%t, provider=%s, compute_generation=%d, volume_dirty=%t)",
			e.Recovery.Recovered, e.Recovery.Provider, e.Recovery.ComputeGeneration, e.Recovery.VolumeDirty)
	}
	if e.RequestID != "" {
		fmt.Fprintf(&b, " (request_id=%s)", e.RequestID)
	}
	return b.String()
}

func (e *APIError) Unwrap() error {
	return e.Err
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
			Recovery:   env.Error.Recovery,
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
