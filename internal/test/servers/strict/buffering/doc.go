// Package serversstrictbuffering is a strict-server regression for response buffering /
// error-handler ordering: JSON strict responses must be marshalled into a buffer BEFORE
// WriteHeader, so a ResponseErrorHandlerFunc can still change the status code if encoding
// fails. Binary and streaming responses delay download headers until the first useful
// body read, so a failed first read can still become a clean error response.
//
// issue #1963 and #1647: std-http-server + strict-server.
package serversstrictbuffering

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
