// Package parameterspassthrough is a regression fixture for component
// parameters that carry a non-JSON `content` (issue #2731).
//
// Such a parameter is read as a plain string from the request, so it keeps the
// string type the templates assign from, even when it is a $ref to a component
// that names a type. Naming it after the component made the generated server
// assign the raw string to `*Note`, and the client pass `*Note` where a string
// was expected, so the code did not compile.
//
// The generated file compiling as part of this package is the guard. The
// oldaliasing package generates the same spec under
// `compatibility.old-aliasing`, where the component's type is a defined type
// rather than an alias of string, so that nothing else can make the two agree.
// The oldparamtypemapping package generates its models under
// `compatibility.old-param-type-mapping`, which keeps the types as they were.
package parameterspassthrough

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config=config.yaml spec.yaml
