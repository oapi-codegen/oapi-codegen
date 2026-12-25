package codegen

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-openapi/jsonpointer"
)

var errNestedRef = errors.New("points inside a component or a path, and its target can't be written inline here, so the target needs to be a component of its own")

// maxAddedSize limits the bytes of JSON that the nested $refs of a document add
// to it. They can contain each other, so it can double with each level.
const maxAddedSize = 5_000_000

// nestedRefResolver replaces the $refs that point inside a component or a
// path, such as #/components/schemas/Invoice/properties/status. Only a whole
// component has a Go type to refer to, so what is written at the target takes
// the place of the $ref: another $ref, or a schema.
type nestedRefResolver struct {
	spec *openapi3.T
	// document returns the spec as it is written, and found has what is at each $ref.
	document func() any
	found    map[string]map[string]any
	// mapped returns whether a discriminator maps to a nested $ref.
	mapped  func() bool
	visited map[any]bool
	// replace has all changes, and addedSize what they add. sizes has it for each $ref.
	replace   []func()
	addedSize int
	sizes     map[string]int
}

// nestedRefTarget is what a nested $ref leads to.
type nestedRefTarget struct {
	// component is the $ref written at the target, or "" for a schema.
	component string
	content   map[string]any
	// extensions has those next to the $refs on the way.
	extensions map[string]any
}

// unchanged returns a function that undoes what the generator does to spec: it
// removes operations and components, and changes the operation IDs.
func unchanged(spec *openapi3.T) func() {
	pathItems := map[*openapi3.PathItem]openapi3.PathItem{}
	operations := map[*openapi3.Operation]openapi3.Operation{}
	if spec.Paths != nil {
		for _, pathItem := range spec.Paths.Map() {
			if pathItem == nil {
				continue
			}
			original := *pathItem
			original.AdditionalOperations = maps.Clone(original.AdditionalOperations)
			pathItems[pathItem] = original
			for _, operation := range pathItem.Operations() {
				operations[operation] = *operation
			}
		}
	}
	var components openapi3.Components
	if spec.Components != nil {
		components = *spec.Components
		components.Schemas = maps.Clone(components.Schemas)
		components.Parameters = maps.Clone(components.Parameters)
		components.Headers = maps.Clone(components.Headers)
		components.RequestBodies = maps.Clone(components.RequestBodies)
		components.Responses = maps.Clone(components.Responses)
		components.Examples = maps.Clone(components.Examples)
		components.Links = maps.Clone(components.Links)
		components.Callbacks = maps.Clone(components.Callbacks)
	}
	return func() {
		for pathItem, original := range pathItems {
			*pathItem = original
		}
		for operation, original := range operations {
			*operation = original
		}
		if spec.Components != nil {
			*spec.Components = components
		}
	}
}

func resolveNestedRefs(spec *openapi3.T) {
	r := nestedRefResolver{
		spec:     spec,
		document: sync.OnceValue(func() any { return asWritten(spec) }),
		found:    map[string]map[string]any{},
		visited:  map[any]bool{},
		sizes:    map[string]int{},
	}
	r.mapped = sync.OnceValue(func() bool { return r.mapsToNestedRef(r.document()) })
	if spec.Paths != nil {
		for _, pathItem := range spec.Paths.Map() {
			r.visitPathItem(pathItem)
		}
	}
	for _, webhook := range spec.Webhooks {
		r.visitPathItem(webhook)
	}
	_ = walkComponents(spec.Components, r.visit)
	if r.addedSize > maxAddedSize {
		return
	}
	for _, replace := range r.replace {
		replace()
	}
}

// checkNoNestedRefs returns an error for a nested $ref that is still in spec.
// Pruning does not see what it uses, so the generated code can be wrong.
func checkNoNestedRefs(spec *openapi3.T) error {
	var refs []string
	record := newRefRecorder(spec, &refs)
	_ = walkSwagger(spec, func(ref RefWrapper) (bool, error) {
		if ref.Ref == "" {
			walkHeaderExamples(ref, record)
		}
		return record(ref)
	})
	refs = slices.DeleteFunc(refs, func(ref string) bool { return !isNestedRef(ref) })
	if len(refs) == 0 {
		return nil
	}
	return fmt.Errorf("%s %w", slices.Min(refs), errNestedRef)
}

// walkHeaderExamples does what walkHeaderRef does not: it visits the examples.
func walkHeaderExamples(ref RefWrapper, visit func(RefWrapper) (bool, error)) {
	if header, ok := ref.SourceRef.(*openapi3.HeaderRef); ok && header.Value != nil {
		for _, example := range header.Value.Examples {
			_ = walkExampleRef(example, visit)
		}
	}
}

// replacedSize returns about how many bytes of JSON take the place of ref, or 0
// when that is a component.
func (r *nestedRefResolver) replacedSize(ref string) int {
	if _, ok := r.sizes[ref]; !ok {
		// This is what a $ref that leads back to itself finds.
		r.sizes[ref] = 0
		if target := r.follow(ref); target.component == "" {
			r.sizes[ref] = r.size(target.content)
		}
	}
	return r.sizes[ref]
}

func (r *nestedRefResolver) size(part any) int {
	size := 1
	switch part := part.(type) {
	case string:
		size += len(part)
	case []any:
		for _, child := range part {
			size = min(size+r.size(child), maxAddedSize+1)
		}
	case map[string]any:
		if ref, _ := part["$ref"].(string); r.follow(ref) != nil {
			return r.replacedSize(ref)
		}
		for keyword, child := range part {
			size = min(size+len(keyword)+r.size(child), maxAddedSize+1)
		}
	}
	return size
}

// visitPathItem visits only what is written next to a $ref. What the $ref leads
// to is visited where it is written, or is in another document.
func (r *nestedRefResolver) visitPathItem(pathItem *openapi3.PathItem) {
	if pathItem == nil || pathItem.Ref == "" {
		_ = walkPathItem(pathItem, r.visit)
		return
	}
	written, _ := asWritten(pathItem).(map[string]any)
	if written["parameters"] != nil {
		for _, parameter := range pathItem.Parameters {
			_ = walkParameterRef(parameter, r.visit)
		}
	}
	for method, operation := range pathItem.Operations() {
		if written[strings.ToLower(method)] != nil {
			_ = walkOperation(operation, r.visit)
		}
	}
}

func (r *nestedRefResolver) visit(ref RefWrapper) (bool, error) {
	if schema, ok := ref.SourceRef.(*openapi3.SchemaRef); ok {
		r.visitSchema(schema, true)
		return false, nil
	}
	if !ref.HasValue || r.visited[ref.SourceRef] {
		return false, nil
	}
	r.visited[ref.SourceRef] = true
	var target *nestedRefTarget
	if ref.Ref != "" {
		if target = r.follow(ref.Ref); target == nil {
			return false, nil
		}
	}
	switch source := ref.SourceRef.(type) {
	case *openapi3.ParameterRef:
		r.replaceRef(&source.Ref, source, source.Value, target)
	case *openapi3.ResponseRef:
		r.replaceRef(&source.Ref, source, source.Value, target)
	case *openapi3.RequestBodyRef:
		r.replaceRef(&source.Ref, source, source.Value, target)
	case *openapi3.HeaderRef:
		r.replaceRef(&source.Ref, source, source.Value, target)
		walkHeaderExamples(ref, r.visit)
	case *openapi3.ExampleRef:
		r.replaceRef(&source.Ref, source, source.Value, target)
	case *openapi3.LinkRef:
		r.replaceRef(&source.Ref, source, source.Value, target)
	case *openapi3.CallbackRef:
		// This does not replace it: a callback can contain itself.
		for _, pathItem := range source.Value.Map() {
			r.visitPathItem(pathItem)
		}
		return false, nil
	}
	return true, nil
}

func (r *nestedRefResolver) visitSchema(ref *openapi3.SchemaRef, replace bool) {
	if ref == nil || ref.Value == nil || r.visited[ref] {
		return
	}
	r.visited[ref] = true
	if ref.Ref != "" {
		target := r.follow(ref.Ref)
		if target == nil {
			// The keywords next to a $ref to a component are a part of this document.
			r.visitSchema(refSiblingSchema(ref, r.spec.IsOpenAPI31OrLater()), true)
			return
		}
		if replace {
			r.replaceSchema(ref, target)
		}
	}
	schema := ref.Value
	// A discriminator can only choose between components. When it is around the
	// union, such as in another member of an allOf, its mapping shows that.
	var chosen openapi3.SchemaRefs
	if schema.Discriminator != nil || r.mapped() {
		chosen = slices.Concat(schema.OneOf, schema.AnyOf)
	}
	for _, child := range schemaChildRefs(schema) {
		r.visitSchema(child, !slices.Contains(chosen, child))
	}
}

// mapsToNestedRef returns whether a discriminator in a part of the document
// maps to a nested $ref that leads to a schema.
func (r *nestedRefResolver) mapsToNestedRef(part any) bool {
	switch part := part.(type) {
	case []any:
		return slices.ContainsFunc(part, r.mapsToNestedRef)
	case map[string]any:
		discriminator, _ := part["discriminator"].(map[string]any)
		mapping, _ := discriminator["mapping"].(map[string]any)
		for _, value := range mapping {
			if ref, ok := value.(string); ok && r.follow(ref) != nil {
				return true
			}
		}
		for _, child := range part {
			if r.mapsToNestedRef(child) {
				return true
			}
		}
	}
	return false
}

func (r *nestedRefResolver) replaceSchema(ref *openapi3.SchemaRef, target *nestedRefTarget) {
	if !r.isTarget(ref, target) {
		return
	}
	extensions := overlay(target.extensions, ref.Extensions)
	if target.component != "" {
		r.replace = append(r.replace, func() { ref.Ref, ref.Extensions = target.component, extensions })
	} else if !r.containsItself(ref) {
		schema := *ref.Value
		schema.Extensions = overlay(schema.Extensions, extensions)
		r.addedSize = min(r.addedSize+r.replacedSize(ref.Ref), maxAddedSize+1)
		r.replace = append(r.replace, func() { *ref = openapi3.SchemaRef{Value: &schema} })
	}
}

func (r *nestedRefResolver) replaceRef(ref *string, source, value any, target *nestedRefTarget) {
	if target == nil || len(target.extensions) > 0 || !reflect.DeepEqual(asWritten(value), target.content) {
		return
	}
	written, _ := asWritten(source).(map[string]any)
	if extensions, others := r.nextToRef(written); len(extensions) == 0 && !others {
		r.addedSize = min(r.addedSize+r.replacedSize(*ref), maxAddedSize+1)
		r.replace = append(r.replace, func() { *ref = target.component })
	}
}

// isTarget returns whether kin-openapi found target for ref too. It does not
// when there is a limit next to the $ref in OpenAPI 3.1, as that is one more
// allOf entry in its value.
func (r *nestedRefResolver) isTarget(ref *openapi3.SchemaRef, target *nestedRefTarget) bool {
	content := target.content
	if r.spec.IsOpenAPI31OrLater() {
		written, _ := asWritten(ref).(map[string]any)
		content = overlay(content, overlay(target.extensions, written))
		delete(content, "$ref")
	}
	return reflect.DeepEqual(asWritten(ref.Value), content)
}

// containsItself returns whether ref is a part of what takes its place. A schema
// that contains itself can't be written inline.
func (r *nestedRefResolver) containsItself(ref *openapi3.SchemaRef) bool {
	seen := map[*openapi3.SchemaRef]bool{}
	var leadsBack func(*openapi3.SchemaRef) bool
	leadsBack = func(part *openapi3.SchemaRef) bool {
		if part == nil || seen[part] {
			return false
		}
		// kin-openapi leaves some $refs that lead back to themselves without a value.
		if part == ref || part.Value == nil {
			return true
		}
		seen[part] = true
		if part.Ref != "" {
			if target := r.follow(part.Ref); target == nil || target.component != "" {
				return leadsBack(refSiblingSchema(part, r.spec.IsOpenAPI31OrLater()))
			}
		}
		return slices.ContainsFunc(schemaChildRefs(part.Value), leadsBack)
	}
	return slices.ContainsFunc(schemaChildRefs(ref.Value), leadsBack)
}

// follow returns the target of a nested $ref, or nil when it is not in this
// document or can't take the place of the $ref.
func (r *nestedRefResolver) follow(ref string) *nestedRefTarget {
	if !isNestedRef(ref) {
		return nil
	}
	var target nestedRefTarget
	seen := map[string]bool{}
	for !seen[ref] {
		seen[ref] = true
		if target.component == "" && !isNestedRef(ref) {
			// A component in an extension does not have a Go type.
			if !strings.HasPrefix(ref, "#/components/") || strings.HasPrefix(ref, "#/components/x-") {
				return nil
			}
			target.component = ref
		}
		target.content = r.lookup(ref)
		next, isRef := target.content["$ref"].(string)
		if !isRef {
			break
		}
		if target.component == "" {
			extensions, others := r.nextToRef(target.content)
			if others {
				return nil
			}
			target.extensions = overlay(extensions, target.extensions)
		}
		ref = next
	}
	if target.content == nil || target.content["$ref"] != nil {
		return nil
	}
	return &target
}

// nextToRef returns the extensions next to a $ref, and whether other keywords
// there have an effect. They have since OpenAPI 3.1.
func (r *nestedRefResolver) nextToRef(written map[string]any) (extensions map[string]any, others bool) {
	extensions = map[string]any{}
	for keyword, value := range written {
		if strings.HasPrefix(keyword, "x-") {
			extensions[keyword] = value
		} else if keyword != "$ref" {
			others = r.spec.IsOpenAPI31OrLater()
		}
	}
	return extensions, others
}

// lookup returns what is written at ref, or nil when it is not in this document.
func (r *nestedRefResolver) lookup(ref string) map[string]any {
	if found, ok := r.found[ref]; ok {
		return found
	}
	// This is what a $ref that leads back to itself finds.
	r.found[ref] = nil
	pointer, err := url.Parse(ref)
	if err != nil || !strings.HasPrefix(ref, "#/") {
		return nil
	}
	target := r.document()
	for token := range strings.SplitSeq(pointer.Fragment[1:], "/") {
		token = jsonpointer.Unescape(token)
		if list, ok := target.([]any); ok {
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(list) {
				return nil
			}
			target = list[i]
			continue
		}
		object, _ := target.(map[string]any)
		seen := map[string]bool{}
		for object != nil && object[token] == nil {
			through, _ := object["$ref"].(string)
			if seen[through] {
				return nil
			}
			seen[through] = true
			object = r.lookup(through)
		}
		target = object[token]
	}
	r.found[ref], _ = target.(map[string]any)
	return r.found[ref]
}

// overlay returns the entries of under and over. Those of over win.
func overlay(under, over map[string]any) map[string]any {
	if len(under) == 0 {
		return over
	}
	result := maps.Clone(under)
	maps.Copy(result, over)
	return result
}

func asWritten(part any) any {
	var written any
	if data, err := json.Marshal(part); err == nil {
		_ = json.Unmarshal(data, &written)
	}
	return written
}

func isNestedRef(ref string) bool {
	return strings.HasPrefix(ref, "#/") && strings.Count(ref, "/") != 3
}
