// Package longop provides helpers for long-running async operations (202 Accepted) and batch limits (spec 5.3).
package longop

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
)

const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
	StatusExpired   = "expired"

	HeaderBackgroundRequest = "Background-Request"
	MaxBatchSize            = 200
)

// Operation is the standard status payload for background jobs/imports/exports (spec 5.3).
type Operation struct {
	ID         uuid.UUID       `json:"id"`
	Kind       string          `json:"kind,omitempty"`
	Status     string          `json:"status"`
	Progress   *int            `json:"progress,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
	Error      map[string]any  `json:"error,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	StartedAt  *time.Time      `json:"started_at,omitempty"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
	ExpiresAt  *time.Time      `json:"expires_at,omitempty"`
}

// IsTerminal reports whether status is a final operation state (spec 5.3).
func IsTerminal(status string) bool {
	switch status {
	case StatusSucceeded, StatusFailed, StatusCancelled, StatusExpired:
		return true
	default:
		return false
	}
}

// Accepted writes 202 Accepted with Location pointing to the status resource (/jobs/{id}, /imports/{id}, ...).
func Accepted(w http.ResponseWriter, location string, op Operation) {
	w.Header().Set("Location", location)
	httpx.JSON(w, http.StatusAccepted, op)
}

// IsBackgroundRequest reports whether the client sent Background-Request: true (does not extend session idle timer).
func IsBackgroundRequest(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get(HeaderBackgroundRequest)), "true")
}

// PollInterval returns the recommended client backoff interval: 1s, 2s, 4s, 8s, capped at 10s (spec 5.3).
func PollInterval(attempt int) time.Duration {
	if attempt <= 0 {
		return time.Second
	}
	if attempt >= 4 {
		return 10 * time.Second
	}
	d := time.Second << attempt
	if d > 10*time.Second {
		return 10 * time.Second
	}
	return d
}

// ErrorProblem converts an error into a problem-shaped map suitable for Operation.Error (never leaking internal causes).
func ErrorProblem(err error) map[string]any {
	e := apierr.From(err)
	m := map[string]any{
		"code":   e.Code,
		"status": e.Status,
		"title":  e.Title,
	}
	if e.Status < 500 && e.Detail != "" {
		m["detail"] = e.Detail
	}
	if len(e.Fields) > 0 {
		m["errors"] = e.Fields
	}
	return m
}

// ValidateBatchSize enforces spec 5.3: batch mutations accept 1..200 items.
func ValidateBatchSize(n int) error {
	if n < 1 || n > MaxBatchSize {
		return apierr.Validation(apierr.Field("/items", apierr.FieldOutOfRange, "Item count must be between 1 and "+strconv.Itoa(MaxBatchSize)))
	}
	return nil
}

// BatchFailure describes one failing element in an all-or-nothing :batchCreate/:batchUpdate request.
type BatchFailure struct {
	ID      string `json:"id,omitempty"`
	Index   int    `json:"index"`
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// BatchValidationError builds the 422 response with per-item pointers and failed_ids extension.
func BatchValidationError(failures []BatchFailure) *apierr.Error {
	fields := make([]apierr.FieldError, 0, len(failures))
	var failedIDs []string
	for _, f := range failures {
		fields = append(fields, apierr.Field("/items/"+strconv.Itoa(f.Index), f.Code, f.Message))
		if f.ID != "" {
			failedIDs = append(failedIDs, f.ID)
		}
	}
	e := apierr.Validation(fields...)
	if len(failedIDs) > 0 {
		e = e.With("failed_ids", failedIDs)
	}
	return e
}
