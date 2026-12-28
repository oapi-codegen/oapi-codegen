package api

import "context"

// Server answers with the body and the parameters it was sent.
type Server struct{}

func (Server) PostThing(_ context.Context, request PostThingRequestObject) (PostThingResponseObject, error) {
	return PostThing200JSONResponse{
		Body:   *request.Body,
		Filter: request.Params.Filter,
		Trace:  request.Params.XTrace,
	}, nil
}
