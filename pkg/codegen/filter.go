package codegen

import (
	"errors"
	"fmt"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func sliceToMap(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, item := range items {
		m[item] = true
	}
	return m
}

func filterOperationsByTag(swagger *openapi3.T, opts Configuration) {
	if len(opts.OutputOptions.ExcludeTags) > 0 {
		operationsWithTags(swagger.Paths, sliceToMap(opts.OutputOptions.ExcludeTags), true)
	}
	if len(opts.OutputOptions.IncludeTags) > 0 {
		operationsWithTags(swagger.Paths, sliceToMap(opts.OutputOptions.IncludeTags), false)
	}
}

func operationsWithTags(paths *openapi3.Paths, tags map[string]bool, exclude bool) {
	if paths == nil {
		return
	}

	for _, pathItem := range paths.Map() {
		ops := pathItem.Operations()
		names := make([]string, 0, len(ops))
		for name, op := range ops {
			if operationHasTag(op, tags) == exclude {
				names = append(names, name)
			}
		}
		for _, name := range names {
			pathItem.SetOperation(name, nil)
		}
	}
}

// operationHasTag returns true if the operation is tagged with any of tags
func operationHasTag(op *openapi3.Operation, tags map[string]bool) bool {
	if op == nil {
		return false
	}
	for _, hasTag := range op.Tags {
		if tags[hasTag] {
			return true
		}
	}
	return false
}

func filterOperationsByOperationID(swagger *openapi3.T, opts Configuration) {
	if len(opts.OutputOptions.ExcludeOperationIDs) > 0 {
		operationsWithOperationIDs(swagger.Paths, sliceToMap(opts.OutputOptions.ExcludeOperationIDs), true)
	}
	if len(opts.OutputOptions.IncludeOperationIDs) > 0 {
		operationsWithOperationIDs(swagger.Paths, sliceToMap(opts.OutputOptions.IncludeOperationIDs), false)
	}
}

func operationsWithOperationIDs(paths *openapi3.Paths, operationIDs map[string]bool, exclude bool) {
	if paths == nil {
		return
	}

	for _, pathItem := range paths.Map() {
		ops := pathItem.Operations()
		names := make([]string, 0, len(ops))
		for name, op := range ops {
			if operationHasOperationID(op, operationIDs) == exclude {
				names = append(names, name)
			}
		}
		for _, name := range names {
			pathItem.SetOperation(name, nil)
		}
	}
}

// operationHasOperationID returns true if the operation has operation id is included in operation ids
func operationHasOperationID(op *openapi3.Operation, operationIDs map[string]bool) bool {
	if op == nil {
		return false
	}
	return operationIDs[op.OperationID]
}

var errIncludeAndExcludeSchemas = errors.New("`include-schemas` and `exclude-schemas` cannot be used together")

// excludedSchemas returns the names of the component schemas for which no Go
// type is generated. Without include-schemas, these are the ones listed in
// exclude-schemas. With it, they are every schema that is neither listed in
// include-schemas nor referenced, directly or not, by one that is: the types
// of the listed schemas refer to the types of those they reference, so these
// have to be generated too.
//
// It must be called before the spec is pruned, so that a name which is not in
// the spec can be told apart from a schema that pruning removed.
func excludedSchemas(spec *openapi3.T, opts OutputOptions) ([]string, error) {
	if len(opts.IncludeSchemas) == 0 {
		return opts.ExcludeSchemas, nil
	}
	if len(opts.ExcludeSchemas) > 0 {
		return nil, errIncludeAndExcludeSchemas
	}

	var schemas openapi3.Schemas
	if spec.Components != nil {
		schemas = spec.Components.Schemas
	}

	included := make(map[string]bool)
	var pending []string
	include := func(name string) {
		if !included[name] {
			included[name] = true
			pending = append(pending, name)
		}
	}

	var unknown []string
	for _, name := range opts.IncludeSchemas {
		if _, ok := schemas[name]; !ok {
			unknown = append(unknown, fmt.Sprintf("%q", name))
			continue
		}
		include(name)
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("`output-options.include-schemas` lists schemas that components/schemas does not define: %s", strings.Join(unknown, ", "))
	}

	isOpenAPI31OrLater := spec.IsOpenAPI31OrLater()
	var record func(ref RefWrapper) (bool, error)
	record = func(ref RefWrapper) (bool, error) {
		if ref.Ref == "" {
			return true, nil
		}
		// Only references within this document are to its components. A
		// reference to another document is generated from that document,
		// and the references within it are relative to it.
		if name, ok := strings.CutPrefix(ref.Ref, "#/components/schemas/"); ok {
			name, _, _ = strings.Cut(name, "/")
			if _, ok := schemas[name]; ok {
				include(name)
			}
		}

		// Stop here: the loop below walks the schema the reference leads to,
		// once. The keywords written next to the reference are a part of
		// this schema though, wherever the reference itself leads.
		if schemaRef, ok := ref.SourceRef.(*openapi3.SchemaRef); ok {
			_ = walkSchemaRef(refSiblingSchema(schemaRef, isOpenAPI31OrLater), record)
		}
		return false, nil
	}

	for len(pending) > 0 {
		name := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		_ = walkSchemaRef(schemas[name], record)
	}

	var excluded []string
	for _, name := range SortedSchemaKeys(schemas) {
		if !included[name] {
			excluded = append(excluded, name)
		}
	}
	return excluded, nil
}

// checkIncludedSchemasArePresent returns an error when pruning removed a
// schema that include-schemas lists, because no operation references it.
// Generating nothing for it, without a word, would leave the user to guess
// why.
func checkIncludedSchemasArePresent(spec *openapi3.T, opts OutputOptions) error {
	var pruned []string
	for _, name := range opts.IncludeSchemas {
		if spec.Components == nil || spec.Components.Schemas[name] == nil {
			pruned = append(pruned, fmt.Sprintf("%q", name))
		}
	}
	if len(pruned) > 0 {
		return fmt.Errorf("`output-options.include-schemas` lists schemas that no operation references, so pruning removed them: %s; set `output-options.skip-prune: true` to generate them", strings.Join(pruned, ", "))
	}
	return nil
}
