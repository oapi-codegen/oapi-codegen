package codegen

import (
	"fmt"
	"go/ast"
	"slices"
	"strings"
)

// ensureExternalRefsInRequestBodyDefinitions ensures that when an externalRef (`$ref` that points to a file that isn't the current spec) is encountered, we make sure we update our underlying `RefType` to make sure that we point to that type.
// This only happens if we have a non-empty `ref` passed in, and that `ref` isn't pointing to something in our file
// NOTE that the pointer here allows us to pass in a reference and edit in-place
func ensureExternalRefsInRequestBodyDefinitions(defs *[]RequestBodyDefinition, ref string) {
	if ref == "" {
		return
	}

	for i, rbd := range *defs {
		ensureExternalRefsInSchema(&rbd.Schema, ref)

		// make sure we then update it in-place
		(*defs)[i] = rbd
	}
}

// ensureExternalRefsInResponseDefinitions ensures that when an externalRef (`$ref` that points to a file that isn't the current spec) is encountered, we make sure we update our underlying `RefType` to make sure that we point to that type.
// This only happens if we have a non-empty `ref` passed in, and that `ref` isn't pointing to something in our file
// NOTE that the pointer here allows us to pass in a reference and edit in-place
func ensureExternalRefsInResponseDefinitions(defs *[]ResponseDefinition, ref string) {
	if ref == "" {
		return
	}

	for i, rd := range *defs {
		for j, rcd := range rd.Contents {
			ensureExternalRefsInSchema(&rcd.Schema, ref)

			// make sure we then update it in-place
			rd.Contents[j] = rcd
		}
		for j, rhd := range rd.Headers {
			// A header that is itself a $ref into another document was
			// already qualified with that document's package.
			if rhd.Schema.IsExternalRef() {
				continue
			}
			ensureExternalRefsInSchema(&rhd.Schema, ref)
			rd.Headers[j] = rhd
		}

		// make sure we then update it in-place
		(*defs)[i] = rd
	}
}

// ensureExternalRefsInParameterDefinitions ensures that when an externalRef (`$ref` that points to a file that isn't the current spec) is encountered, we make sure we update our underlying `RefType` to make sure that we point to that type.
// This only happens if we have a non-empty `ref` passed in, and that `ref` isn't pointing to something in our file
// NOTE that the pointer here allows us to pass in a reference and edit in-place
func ensureExternalRefsInParameterDefinitions(defs *[]ParameterDefinition, ref string) {
	if ref == "" {
		return
	}

	for i, pd := range *defs {
		ensureExternalRefsInSchema(&pd.Schema, ref)

		// make sure we then update it in-place
		(*defs)[i] = pd
	}
}

// externalPackageFor returns the imported Go package name for a `$ref` that
// targets a file outside the current spec. Returns an empty string when the
// ref is empty, points within the current spec, or has no import-mapping.
func externalPackageFor(ref string) string {
	if ref == "" {
		return ""
	}
	parts := strings.SplitN(ref, "#", 2)
	if pack, ok := globalState.importMapping[parts[0]]; ok {
		return pack.Name
	}
	return ""
}

// ensureExternalRefsInSchema ensures that when an externalRef (`$ref` that points to a file that isn't the current spec) is encountered, we make sure we update our underlying `RefType` to make sure that we point to that type.
//
// This only happens if we have a non-empty `ref` passed in, and that `ref` isn't pointing to something in our file
//
// The schema's Go type was generated in the context of the external document,
// so the type names in it are declared by the imported package. Only those
// names are qualified: builtins, locally-declared types in AdditionalTypes,
// names already qualified with a package, and the syntax around them (`[]`,
// `*`, `map[...]`, struct literals) are kept.
//
// NOTE that the pointer here allows us to pass in a reference and edit in-place
func ensureExternalRefsInSchema(schema *Schema, ref string) {
	pkg := externalPackageFor(ref)
	if pkg == "" {
		return
	}

	var localNames map[string]bool
	if len(schema.AdditionalTypes) > 0 {
		localNames = make(map[string]bool, len(schema.AdditionalTypes))
		collectLocalTypeNames(schema, localNames)
	}
	qualifySchemaExternalRefs(schema, pkg, localNames)
}

func collectLocalTypeNames(schema *Schema, out map[string]bool) {
	if schema == nil {
		return
	}
	for i := range schema.AdditionalTypes {
		td := &schema.AdditionalTypes[i]
		if td.TypeName != "" {
			out[td.TypeName] = true
		}
		collectLocalTypeNames(&td.Schema, out)
	}
}

func qualifySchemaExternalRefs(schema *Schema, pkg string, localNames map[string]bool) {
	switch {
	case isExternalTypeName(schema.GoType) && !localNames[schema.GoType]:
		// A named type of the imported package is referred to as a $ref
		// to it would be. This wins over a RefType the schema already
		// carries, as it always has, so generated code keeps its types.
		schema.RefType = fmt.Sprintf("%s.%s", pkg, schema.GoType)
	case strings.HasPrefix(schema.GoType, "struct {"):
		// A struct literal is spelled out in place, so its fields must
		// name the imported package's types. One hoisted into a locally
		// declared type keeps its local RefType while still qualifying
		// the external types inside its struct definition; one pointing
		// at an external named type is left alone.
		if schema.RefType == "" || localNames[schema.RefType] {
			schema.GoType = qualifyExternalTypeNamesExcluding(schema.GoType, pkg, localNames)
		}
	case schema.RefType != "":
		if !localNames[schema.RefType] {
			schema.RefType = qualifyExternalTypeNamesExcluding(schema.RefType, pkg, localNames)
		}
	default:
		schema.GoType = qualifyExternalTypeNamesExcluding(schema.GoType, pkg, localNames)
	}

	// Qualify union branch types. Each UnionElement was resolved as a
	// local reference by the union generator (e.g. "Bionicle"); when the
	// enclosing schema came from an externally-ref'd file the branches
	// actually live in the imported package, so the As/From/Merge
	// methods generated by union.tmpl must use "<pkg>.Bionicle" instead.
	// Builtins and locally-declared inline union variants stay unqualified.
	if len(schema.UnionElements) > 0 {
		elems := slices.Clone(schema.UnionElements)
		for i, elem := range elems {
			s := string(elem)
			if !strings.Contains(s, ".") && !isPredeclaredType(s) && !localNames[s] {
				elems[i] = UnionElement(fmt.Sprintf("%s.%s", pkg, s))
			}
		}
		schema.UnionElements = elems
	}

	if schema.AdditionalPropertiesType != nil {
		ap := *schema.AdditionalPropertiesType
		qualifySchemaExternalRefs(&ap, pkg, localNames)
		schema.AdditionalPropertiesType = &ap
	}

	if len(schema.Properties) > 0 {
		props := slices.Clone(schema.Properties)
		for i := range props {
			qualifySchemaExternalRefs(&props[i].Schema, pkg, localNames)
		}
		schema.Properties = props
	}

	if len(schema.AdditionalTypes) > 0 {
		addTypes := slices.Clone(schema.AdditionalTypes)
		for i := range addTypes {
			qualifySchemaExternalRefs(&addTypes[i].Schema, pkg, localNames)
		}
		schema.AdditionalTypes = addTypes
	}
}

// isExternalTypeName reports whether goType is a single unqualified type name
// that is not a Go builtin, such as the name of a generated model. A name in
// parentheses is not one: the caller spells the qualified name from goType as
// written.
func isExternalTypeName(goType string) bool {
	expr, _, ok := parseGoType(goType)
	if !ok {
		return false
	}
	ident, isIdent := expr.(*ast.Ident)
	return isIdent && !isPredeclaredType(ident.Name)
}

// qualifyExternalTypeNames qualifies with pkg every unqualified type name in
// the Go type expression typeExpr that is not a Go builtin, for example
// "[]Foo" becomes "[]pkg.Foo" and "struct { F *Foo `json:...` }" becomes
// "struct { F *pkg.Foo `json:...` }". Builtins ("any", "*string"), names that
// already carry a package ("time.Time") and everything else in typeExpr,
// including field names, tags and comments, are left as they are. An
// expression that does not parse is returned unchanged.
func qualifyExternalTypeNames(typeExpr, pkg string) string {
	return qualifyExternalTypeNamesExcluding(typeExpr, pkg, nil)
}

func qualifyExternalTypeNamesExcluding(typeExpr, pkg string, localNames map[string]bool) string {
	expr, fset, ok := parseGoType(typeExpr)
	if !ok {
		return typeExpr
	}
	// Rewritten from the end, so an insertion doesn't move the ones before.
	var offsets []int
	typeIdents(expr, func(id *ast.Ident) bool {
		if !isPredeclaredType(id.Name) && !localNames[id.Name] {
			offsets = append(offsets, fset.Position(id.Pos()).Offset)
		}
		return true
	})
	qualified := typeExpr
	for _, offset := range slices.Backward(offsets) {
		qualified = qualified[:offset] + pkg + "." + qualified[offset:]
	}
	return qualified
}
