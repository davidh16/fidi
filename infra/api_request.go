package infra

import (
	"context"
	"io"
	"net/http"
)

// apiRequest is one HTTP request of an infra client, and a nil requestBody sends no body.
type apiRequest struct {
	method      string
	requestUrl  string
	headers     map[string]string
	requestBody io.Reader
}

// apiResponse is the status code and the whole body of an answer.
type apiResponse struct {
	statusCode int
	body       []byte
}

// sendApiRequest sends request with httpClient, and reads the whole answer.
func sendApiRequest(ctx context.Context, httpClient *http.Client, request apiRequest) (*apiResponse, error) {
	httpRequest, err := http.NewRequestWithContext(
		ctx,
		request.method,
		request.requestUrl,
		request.requestBody,
	)
	if err != nil {
		return nil, err
	}

	for headerName, headerValue := range request.headers {
		httpRequest.Header.Set(headerName, headerValue)
	}

	httpResponse, err := httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}

	defer httpResponse.Body.Close()

	responseBody, err := io.ReadAll(httpResponse.Body)
	if err != nil {
		return nil, err
	}

	return &apiResponse{
		statusCode: httpResponse.StatusCode,
		body:       responseBody,
	}, nil
}
