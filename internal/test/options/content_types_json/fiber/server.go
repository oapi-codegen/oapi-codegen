package api

import (
	"context"
	"errors"
)

// Server answers with the body and the parameters it was sent.
type Server struct{}

func (Server) PostThing(_ context.Context, request PostThingRequestObject) (PostThingResponseObject, error) {
	return PostThing200JSONResponse{
		Body:   *request.Body,
		Filter: request.Params.Filter,
		Trace:  request.Params.XTrace,
	}, nil
}

func (Server) PutWidget(_ context.Context, request PutWidgetRequestObject) (PutWidgetResponseObject, error) {
	if request.WidgetBody != nil {
		return PutWidget200WidgetResponse(*request.WidgetBody), nil
	}
	if request.JSONBody != nil {
		return PutWidget200JSONResponse(*request.JSONBody), nil
	}
	return nil, errors.New("no body in a media type this operation declares")
}
