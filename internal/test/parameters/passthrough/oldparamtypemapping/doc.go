// Package oldparamtypemapping generates the pass-through fixture's spec with
// `compatibility.old-param-type-mapping`, which keeps what was generated
// before issue #2731 was fixed: each component parameter's type is a defined
// type (`type Note string`), and the fields of the parameter structs are
// typed by it.
//
// Only the models are generated. A client or a server for these parameters
// assigns plain strings to those fields, and so does not compile with this
// option; it is there for those who generate the models alone, and have code
// which depends on the types being distinct from string.
package oldparamtypemapping

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml ../spec.yaml
