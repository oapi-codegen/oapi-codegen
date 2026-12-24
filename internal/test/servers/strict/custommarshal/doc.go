// Package custommarshal is a regression fixture for
// https://github.com/oapi-codegen/oapi-codegen/issues/2705: a strict-server
// JSON response type is declared as a defined type over its schema's Go type
// (`type GetTime200JSONResponse time.Time`), so it lacks that type's
// MarshalJSON or MarshalText, and the visitor encoded the response without
// them. The visitor now encodes it as the schema's Go type, unless the
// response type has a marshaler of its own.
//
// spec.yaml is generated once per strict framework with its own template
// (stdhttp, fiber, iris), and $refs reusable responses from ext.yaml, which is
// generated into the ext package.
//
// It is also generated as a client. The client decodes a response into the
// schema's Go type directly, so each framework's tests also check that the
// client reads back the value the visitor wrote: a response type that encodes
// differently from its schema's Go type fails that round trip.
package custommarshal

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.ext.yaml ext.yaml
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.stdhttp.yaml spec.yaml
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.fiber.yaml spec.yaml
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.iris.yaml spec.yaml
//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.client.yaml spec.yaml
