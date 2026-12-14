// Package serverclient é o cliente HTTP tipado para o mesh-server,
// seguindo docs/API_CONTRACT.md. Nunca recebe magnet links, infohashes
// ou URLs de fontes — apenas títulos sanitizados (lote máx. de 50).
package serverclient

import (
	"errors"
	"fmt"
	"net/http"
)

// ErrOffline indica falha de rede/conexão com o mesh-server. O uso local
// (biblioteca, fontes indexadas, downloads) não deve ser bloqueado por ela.
var ErrOffline = errors.New("serverclient: servidor offline ou inacessível")

// ErrInvalidBatchSize indica lote de ResolveTitles fora do intervalo 1–50.
var ErrInvalidBatchSize = errors.New("serverclient: lote de títulos deve ter entre 1 e 50 itens")

// ErrUnauthorized indica credencial ausente, inválida, expirada ou revogada
// (HTTP 401, inclusive falha de refresh). A sessão local deve ser limpa e o
// usuário levado de volta ao login.
var ErrUnauthorized = errors.New("serverclient: não autenticado (401)")

// ErrForbidden indica acesso negado por conta não ativa (pending/suspended)
// ou permissão insuficiente (HTTP 403) em rota autenticada.
var ErrForbidden = errors.New("serverclient: acesso negado (403)")

// IsAuthError reports whether err means the saved session is no longer
// valid (401/403, including a failed token refresh). Offline and other
// transient errors return false — the local session must be preserved.
func IsAuthError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrForbidden) {
		return true
	}
	var apiErr *ApiError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == 401 || apiErr.StatusCode == 403
	}
	return false
}

// IsNotFound reports whether err is an HTTP 404 from the server.
func IsNotFound(err error) bool {
	var apiErr *ApiError
	return errors.As(err, &apiErr) && apiErr.StatusCode == 404
}

// IsUnauthorized reports whether err is a 401 auth failure.
func IsUnauthorized(err error) bool {
	if errors.Is(err, ErrUnauthorized) {
		return true
	}
	var apiErr *ApiError
	return errors.As(err, &apiErr) && apiErr.StatusCode == 401
}

// IsForbidden reports whether err is a 403 auth failure.
func IsForbidden(err error) bool {
	if errors.Is(err, ErrForbidden) {
		return true
	}
	var apiErr *ApiError
	return errors.As(err, &apiErr) && apiErr.StatusCode == 403
}

// ApiError é o envelope de erro padronizado do contrato:
// { "error": { "code": "...", "message": "..." } }
type ApiError struct {
	StatusCode int    `json:"status_code"`
	Code       string `json:"code"`
	Message    string `json:"message"`
}

func (e *ApiError) Error() string {
	if e.Code != "" && e.Message != "" {
		return fmt.Sprintf("serverclient: %s (HTTP %d): %s", e.Code, e.StatusCode, e.Message)
	}
	if e.Message != "" {
		return fmt.Sprintf("serverclient: HTTP %d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("serverclient: HTTP %d (%s)", e.StatusCode, e.Code)
}

// defaultCodeForStatus mapeia o status ao error.code padrão do contrato.
func defaultCodeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "BAD_REQUEST"
	case http.StatusUnauthorized:
		return "UNAUTHORIZED"
	case http.StatusForbidden:
		return "FORBIDDEN"
	case http.StatusNotFound:
		return "NOT_FOUND"
	case http.StatusConflict:
		return "CONFLICT"
	case http.StatusRequestEntityTooLarge:
		return "PAYLOAD_TOO_LARGE"
	case http.StatusUnprocessableEntity:
		return "VALIDATION_ERROR"
	case http.StatusTooManyRequests:
		return "RATE_LIMIT_EXCEEDED"
	default:
		return "INTERNAL_ERROR"
	}
}
