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
