// Package oldaliasing generates the pass-through fixture's spec with
// `compatibility.old-aliasing`. Each component parameter's type is then a
// defined type (`type Note string`) which a plain string cannot be assigned
// to, so the generated file compiles only while the fields and arguments of
// pass-through parameters are themselves strings (issue #2731).
package oldaliasing

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml ../spec.yaml
