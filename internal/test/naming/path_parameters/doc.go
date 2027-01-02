// Package namingpathparameters exercises path parameters named as something the
// generated functions already use: a package ("url"), an argument or a variable
// ("request"), a predeclared identifier ("string"), or a field of the strict
// server's request object ("body", "params").
package namingpathparameters

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
