// Package namingresponseenvelopes verifies that a strict server embeds the
// envelope of a components/responses entry under the name it is declared
// with, when resolve-type-name-collisions gives the response's model type a
// different name. The envelopes are named after the component
// (OutcomeJSONResponse), whatever the model type is called (OutcomeResponse).
package namingresponseenvelopes

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
