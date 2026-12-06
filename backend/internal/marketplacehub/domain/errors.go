package domain

import (
	"errors"
	"fmt"
	"net/http"
)

// AppError represents a structured HTTP-aware application error.
type AppError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	HTTPStatus int    `json:"-"`
	Details    any    `json:"details,omitempty"`
	Cause      error  `json:"-"`
}

func (e *AppError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s (%v)", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error {
	return e.Cause
}

func NewBadRequest(code, msg string, details any) *AppError {
	return &AppError{Code: code, Message: msg, HTTPStatus: http.StatusBadRequest, Details: details}
}

func NewNotFound(code, msg string) *AppError {
	return &AppError{Code: code, Message: msg, HTTPStatus: http.StatusNotFound}
}

func NewUnauthorized(code, msg string) *AppError {
	return &AppError{Code: code, Message: msg, HTTPStatus: http.StatusUnauthorized}
}

func NewUnprocessable(code, msg string, details any) *AppError {
	return &AppError{Code: code, Message: msg, HTTPStatus: http.StatusUnprocessableEntity, Details: details}
}

func NewNotImplemented(marketplace MarketplaceID, feature string) *AppError {
	return &AppError{
		Code:       "NOT_IMPLEMENTED",
		Message:    fmt.Sprintf("A funcionalidade '%s' para o marketplace '%s' está estruturada e aguarda ativação das credenciais/regras específicas.", feature, marketplace),
		HTTPStatus: http.StatusNotImplemented,
	}
}

func NewUpstreamError(marketplace MarketplaceID, status int, msg string, details any) *AppError {
	httpStatus := http.StatusBadGateway
	if status >= 400 && status < 500 {
		httpStatus = status
	}
	return &AppError{
		Code:       fmt.Sprintf("%s_UPSTREAM_ERROR", marketplace),
		Message:    msg,
		HTTPStatus: httpStatus,
		Details:    details,
	}
}

func AsAppError(err error) (*AppError, bool) {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr, true
	}
	return nil, false
}
