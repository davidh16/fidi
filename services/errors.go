package services

import "net/http"

const InternalErrMessage = "The server failed to process the request."

type BusinessError struct {
	Status        int    `json:"status"`
	Message       string `json:"message"`
	ErrorCategory string `json:"error_category"`
	OriginalError error
}

func (businessError *BusinessError) Error() string {
	return businessError.Message
}

func (businessError *BusinessError) Unwrap() error {
	return businessError.OriginalError
}

func BadRequest(errorCategory string, message string, originalError error) *BusinessError {
	return &BusinessError{
		Status:        http.StatusBadRequest,
		Message:       message,
		ErrorCategory: errorCategory,
		OriginalError: originalError,
	}
}

func Unauthorized(errorCategory string, message string, originalError error) *BusinessError {
	return &BusinessError{
		Status:        http.StatusUnauthorized,
		Message:       message,
		ErrorCategory: errorCategory,
		OriginalError: originalError,
	}
}

func NotFound(errorCategory string, message string, originalError error) *BusinessError {
	return &BusinessError{
		Status:        http.StatusNotFound,
		Message:       message,
		ErrorCategory: errorCategory,
		OriginalError: originalError,
	}
}

func Conflict(errorCategory string, message string, originalError error) *BusinessError {
	return &BusinessError{
		Status:        http.StatusConflict,
		Message:       message,
		ErrorCategory: errorCategory,
		OriginalError: originalError,
	}
}

func Internal(errorCategory string, originalError error) *BusinessError {
	return &BusinessError{
		Status:        http.StatusInternalServerError,
		Message:       InternalErrMessage,
		ErrorCategory: errorCategory,
		OriginalError: originalError,
	}
}
