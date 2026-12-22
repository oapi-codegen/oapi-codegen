package serversstrictmulticontentfiber

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oapi-codegen/testutil"
)

// uploadServer records what the strict handler passed to Upload.
type uploadServer struct {
	StrictServerInterface

	contentType string
	body        []byte
}

func (s *uploadServer) Upload(ctx context.Context, request UploadRequestObject) (UploadResponseObject, error) {
	s.contentType = request.ContentType
	if request.Body != nil {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			return nil, err
		}
		s.body = body
	}
	return Upload204Response{}, nil
}

// image/jpeg and image/png share the request object's Body field, so the
// handler must fill it for either of them, and set ContentType to tell which
// one the request was sent with (issue #1858).
func TestUploadSharedBody(t *testing.T) {
	for _, contentType := range []string{"image/jpeg", "image/png"} {
		t.Run(contentType, func(t *testing.T) {
			server := &uploadServer{}
			app := fiber.New()
			RegisterHandlers(app, NewStrictHandler(server, nil))

			data := []byte("sent as " + contentType)
			rr := testutil.NewRequest().Post("/upload").WithContentType(contentType).WithBody(data).GoWithHTTPHandler(t, adaptor.FiberApp(app)).Recorder
			require.Equal(t, http.StatusNoContent, rr.Code)
			assert.Equal(t, contentType, server.contentType)
			assert.Equal(t, data, server.body)
		})
	}
}
