package api

import "context"

// Server answers with the field of the request object which holds the body.
type Server struct{}

func (Server) PostDocument(_ context.Context, request PostDocumentRequestObject) (PostDocumentResponseObject, error) {
	field := "none"
	set := func(name string) {
		if field != "none" {
			name = field + " and " + name
		}
		field = name
	}
	if request.JSONBody != nil {
		set("JSONBody")
	}
	if request.ApplicationJSONPatchPlusJSONBody != nil {
		set("ApplicationJSONPatchPlusJSONBody")
	}
	if request.ApplicationJSONVersion2Body != nil {
		set("ApplicationJSONVersion2Body")
	}
	if request.TextBody != nil {
		set("TextBody")
	}
	if request.Body != nil {
		set("Body")
	}
	return PostDocument200TextResponse(field), nil
}
