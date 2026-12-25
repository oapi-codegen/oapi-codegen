package serversstrictmultipartwildcard

import (
	"context"
	"io"
	"mime/multipart"
	"net/textproto"
)

type strictServer struct{}

func writeJSONPart(writer *multipart.Writer) error {
	part, err := writer.CreatePart(textproto.MIMEHeader{"Content-Type": []string{"application/json"}})
	if err != nil {
		return err
	}
	_, err = io.WriteString(part, `{"ok":true}`)
	return err
}

func (strictServer) GetWildcardMultipart(context.Context, GetWildcardMultipartRequestObject) (GetWildcardMultipartResponseObject, error) {
	return GetWildcardMultipartdefaultMultipartResponse{
		Body:        writeJSONPart,
		StatusCode:  200,
		ContentType: "multipart/baz",
	}, nil
}

func (strictServer) GetWildcardMultipartFixedStatus(context.Context, GetWildcardMultipartFixedStatusRequestObject) (GetWildcardMultipartFixedStatusResponseObject, error) {
	return GetWildcardMultipartFixedStatus200MultipartResponse{
		Body:        writeJSONPart,
		ContentType: "multipart/baz",
	}, nil
}

func (strictServer) GetFormData(context.Context, GetFormDataRequestObject) (GetFormDataResponseObject, error) {
	return GetFormData200MultipartResponse(writeJSONPart), nil
}

func (strictServer) GetMixed(context.Context, GetMixedRequestObject) (GetMixedResponseObject, error) {
	return GetMixed200MultipartResponse(writeJSONPart), nil
}
