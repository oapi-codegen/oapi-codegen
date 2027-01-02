package codegen

import (
	"fmt"
)

const (
	// extPropGoType overrides the generated type definition. When
	// resolve-type-name-collisions is enabled, the collision resolver
	// controls the final Go type name; this extension controls what
	// that name aliases or refers to.
	extPropGoType = "x-go-type"
	// extPropGoTypeSkipOptionalPointer specifies that optional fields should
	// be the type itself instead of a pointer to the type.
	extPropGoTypeSkipOptionalPointer = "x-go-type-skip-optional-pointer"
	// extPropGoImport specifies the module to import which provides above type
	extPropGoImport = "x-go-type-import"
	// extGoName is used to override a field name
	extGoName = "x-go-name"
	// extGoTypeName overrides a generated typename. When
	// resolve-type-name-collisions is enabled, the collision resolver
	// controls the top-level Go type name; this extension controls
	// the name of the underlying type definition that gets aliased.
	extGoTypeName        = "x-go-type-name"
	extPropGoJsonIgnore  = "x-go-json-ignore"
	extPropOmitEmpty     = "x-omitempty"
	extPropOmitZero      = "x-omitzero"
	extPropExtraTags     = "x-oapi-codegen-extra-tags"
	extEnumVarNames      = "x-enum-varnames"
	extEnumNames         = "x-enumNames"
	extGoEnumCI          = "x-go-enum-ci"
	extDeprecationReason = "x-deprecated-reason"
	extOrder             = "x-order"
	// extOapiCodegenEnumMerge chooses how schema-merging-behavior v3 merges
	// the enums of an allOf's members: "intersection", the default, allows
	// the values every enum allows, which is what allOf means and what
	// validators check; "union" allows the values of any of them, for a
	// composition that adds values to an enum. v2 always takes the union.
	extOapiCodegenEnumMerge = "x-oapi-codegen-enum-merge"
	// extOapiCodegenOnlyHonourGoName is to be used to explicitly enforce the generation of a field as the `x-go-name` extension has describe it.
	// This is intended to be used alongside the `allow-unexported-struct-field-names` Compatibility option
	extOapiCodegenOnlyHonourGoName = "x-oapi-codegen-only-honour-go-name"
)

// extParseEnumMerge reports whether an x-oapi-codegen-enum-merge value asks
// for the union of the members' enums.
func extParseEnumMerge(extPropValue any) (bool, error) {
	switch extPropValue {
	case "union":
		return true, nil
	case "intersection":
		return false, nil
	}
	return false, fmt.Errorf(`must be "union" or "intersection", not %v`, extPropValue)
}

func extString(extPropValue any) (string, error) {
	str, ok := extPropValue.(string)
	if !ok {
		return "", fmt.Errorf("failed to convert type: %T", extPropValue)
	}
	return str, nil
}

// extTypeName parses an extension whose value is the name of a Go type
// (`x-go-type-name`, and `x-go-name` on a component). The name is written
// into the generated source as it is, so it has to be an identifier.
func extTypeName(extPropValue any) (string, error) {
	name, err := extString(extPropValue)
	if err != nil {
		return "", err
	}
	if err := checkGoIdentifier(name, "the name"); err != nil {
		return "", err
	}
	return name, nil
}

// extGoType parses an `x-go-type` extension. The type is written into the
// generated source as it is, so it has to be a type expression (see
// checkGoTypeExpression).
func extGoType(extPropValue any) (string, error) {
	goType, err := extString(extPropValue)
	if err != nil {
		return "", err
	}
	if err := checkGoTypeExpression(goType, "the type"); err != nil {
		return "", err
	}
	return goType, nil
}

func extParsePropGoTypeSkipOptionalPointer(extPropValue any) (bool, error) {
	goTypeSkipOptionalPointer, ok := extPropValue.(bool)
	if !ok {
		return false, fmt.Errorf("failed to convert type: %T", extPropValue)
	}
	return goTypeSkipOptionalPointer, nil
}

// extParseGoFieldName parses an `x-go-name` extension on a property or a
// parameter. The name is normalized into an identifier before it is written
// (see goFieldName), unless it is to be kept as it is, which is done only
// for a name that is an identifier.
func extParseGoFieldName(extPropValue any) (string, error) {
	return extString(extPropValue)
}

func extParseOmitEmpty(extPropValue any) (bool, error) {
	omitEmpty, ok := extPropValue.(bool)
	if !ok {
		return false, fmt.Errorf("failed to convert type: %T", extPropValue)
	}
	return omitEmpty, nil
}

func extParseOmitZero(extPropValue any) (bool, error) {
	omitZero, ok := extPropValue.(bool)
	if !ok {
		return false, fmt.Errorf("failed to convert type: %T", extPropValue)
	}
	return omitZero, nil
}

// extExtraTags parses an `x-oapi-codegen-extra-tags` extension. The keys and
// values are tag text the document's author wrote as such: ValidateSpec
// reports a key that no tag can have, and structTag keeps whatever is
// written from ending the tag.
func extExtraTags(extPropValue any) (map[string]string, error) {
	tagsI, ok := extPropValue.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("failed to convert type: %T", extPropValue)
	}
	tags := make(map[string]string, len(tagsI))
	for k, v := range tagsI {
		vs, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("failed to convert type: %T", v)
		}
		tags[k] = vs
	}
	return tags, nil
}

func extParseGoJsonIgnore(extPropValue any) (bool, error) {
	goJsonIgnore, ok := extPropValue.(bool)
	if !ok {
		return false, fmt.Errorf("failed to convert type: %T", extPropValue)
	}
	return goJsonIgnore, nil
}

func extParseEnumVarNames(extPropValue any) ([]string, error) {
	namesI, ok := extPropValue.([]any)
	if !ok {
		return nil, fmt.Errorf("failed to convert type: %T", extPropValue)
	}
	names := make([]string, len(namesI))
	for i, v := range namesI {
		vs, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("failed to convert type: %T", v)
		}
		names[i] = vs
	}
	return names, nil
}

func extParseGoEnumCI(extPropValue any) (bool, error) {
	ci, ok := extPropValue.(bool)
	if !ok {
		return false, fmt.Errorf("failed to convert type: %T", extPropValue)
	}
	return ci, nil
}

func extParseDeprecationReason(extPropValue any) (string, error) {
	return extString(extPropValue)
}

func extParseOapiCodegenOnlyHonourGoName(extPropValue any) (bool, error) {
	onlyHonourGoName, ok := extPropValue.(bool)
	if !ok {
		return false, fmt.Errorf("failed to convert type: %T", extPropValue)
	}
	return onlyHonourGoName, nil
}
