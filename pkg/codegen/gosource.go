package codegen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

// This file holds what stands between the text of an OpenAPI document and the
// Go source the generator writes.
//
// Text from a document reaches the source in a small number of ways, and each
// has one function here that makes the text safe for it:
//
//   - between the double quotes of a string literal: goStringContent;
//   - in a line comment: goCommentText;
//   - in a struct tag: structTag, with structTagValue for a name in it;
//   - as JSON in a raw string literal: jsonInRawString;
//   - as Go code (an identifier, a type, a status code): there is nothing to
//     escape, so the text either is the code it claims to be or is refused,
//     by the check* functions.
//
// The values the templates read are passed through these functions where
// they are built, so a template writes `"{{.ParamName}}"` and gets a correct
// string literal whatever the name is. ValidateSpec applies the same checks
// to a whole document up front, to report everything wrong with it at once
// and in the document's terms; the source is sound without it.

// goStringContent returns s as the contents of an interpreted Go string
// literal: what goes between the double quotes for the literal to have the
// value s. Text without quotes, backslashes or control characters is
// returned as it is.
//
// The result has no line break in it either, and so is also safe in a line
// comment.
func goStringContent(s string) string {
	quoted := strconv.Quote(s)
	return quoted[1 : len(quoted)-1]
}

// goCommentText returns s for use in a line comment: control characters,
// which include the line breaks that would end the comment, are written as
// escape sequences, and so is a byte order mark, which Go source may not
// have anywhere but at its start. Other text is returned as it is.
func goCommentText(s string) string {
	if !strings.ContainsFunc(s, notInGoSource) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if notInGoSource(r) {
			quoted := strconv.QuoteRune(r)
			b.WriteString(quoted[1 : len(quoted)-1])
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// notInGoSource reports whether a character cannot be written as itself in
// a line comment or a raw string literal: a control character, or a byte
// order mark, which the Go scanner refuses anywhere but at the start of a
// file (SanitizeCode removes the ones the generated code has).
func notInGoSource(r rune) bool {
	return unicode.IsControl(r) || r == '\uFEFF'
}

// structTagValue returns s for use between the double quotes of a struct
// tag's value, as in `json:"<s>,omitempty"`. reflect.StructTag reads that
// value as a Go string literal, so s is written as one.
func structTagValue(s string) string {
	return goStringContent(s)
}

// structTag returns the struct tag for the given keys and values as Go
// source: a raw string literal, back quotes included.
//
// A raw string literal ends at the first back quote and has no way to escape
// one, so a back quote in a value is written as \x60, which
// reflect.StructTag reads back as a back quote. The values are otherwise
// written as they are: a name in a value has been through structTagValue,
// and the value of an x-oapi-codegen-extra-tags entry is tag text the
// document's author wrote as such.
func structTag(tags map[string]string) string {
	keys := SortedMapKeys(tags)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf(`%s:"%s"`, k, tags[k])
	}
	return "`" + strings.ReplaceAll(strings.Join(parts, " "), "`", `\x60`) + "`"
}

// jsonString returns s as a JSON string, quotes included, for use in a raw
// Go string literal. A raw string literal is written as it is, so what
// cannot be in one is written as a JSON escape instead: a back quote, which
// would end the literal, and every character that is not printable, among
// them the byte order mark, which Go source may not have anywhere but at its
// start. Printable text is returned as it is, between the quotes.
func jsonString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	// Keep <, > and & as they are: the JSON is not going into HTML.
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		// Encoding a string cannot fail.
		panic(err)
	}
	encoded := strings.TrimSuffix(buf.String(), "\n")

	var b strings.Builder
	for _, r := range encoded {
		switch {
		case r != '`' && strconv.IsPrint(r):
			b.WriteRune(r)
		case r > 0xFFFF:
			// JSON writes a character outside the basic plane as a
			// surrogate pair.
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, hi, lo)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}

// checkGoIdentifier reports an error unless value is a Go identifier that is
// not a keyword. what describes the value for the message.
func checkGoIdentifier(value, what string) error {
	if !token.IsIdentifier(value) {
		return fmt.Errorf("%s must be a valid Go identifier: %q", what, value)
	}
	return nil
}

// checkGoTypeExpression reports an error unless value is a Go type
// expression (the `x-go-type` extension): a name, possibly of another
// package, a pointer, slice, array, map, channel, function, struct or
// interface type, or an instantiation of a generic type.
//
// The type is written into the generated source as it is, in every place
// the type of the schema is named, so it has to be a type and nothing else.
// The value is parsed, and everything in it has to be part of a type: there
// is no call, function body or literal in one, which leaves nothing that
// could be run, and one balanced expression cannot end the declaration it is
// written in and start another.
//
// Quotes and back quotes are refused although a struct type may have tags:
// the type is also written inside string literals, in messages. Comments are
// refused because one would hide what follows the type on its line.
func checkGoTypeExpression(value, what string) error {
	for _, r := range value {
		if r == '"' || r == '`' || unicode.IsControl(r) {
			return fmt.Errorf("%s must be a Go type expression and may not contain %s: %q", what, describeRune(r), value)
		}
	}
	if strings.Contains(value, "//") || strings.Contains(value, "/*") {
		return fmt.Errorf("%s must be a Go type expression and may not contain a comment: %q", what, value)
	}
	expr, err := parser.ParseExpr(value)
	if err != nil || !isGoTypeExpression(expr) {
		return fmt.Errorf("%s must be a Go type expression: %q", what, value)
	}
	return nil
}

// isGoTypeExpression reports whether everything in a parsed expression is
// part of a type.
func isGoTypeExpression(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		// pkg.Type
		return isGoTypeExpression(t.X)
	case *ast.StarExpr:
		return isGoTypeExpression(t.X)
	case *ast.ParenExpr:
		return isGoTypeExpression(t.X)
	case *ast.ArrayType:
		return (t.Len == nil || isGoConstantExpression(t.Len)) && isGoTypeExpression(t.Elt)
	case *ast.MapType:
		return isGoTypeExpression(t.Key) && isGoTypeExpression(t.Value)
	case *ast.ChanType:
		return isGoTypeExpression(t.Value)
	case *ast.FuncType:
		return t.TypeParams == nil && areGoTypeFields(t.Params) && areGoTypeFields(t.Results)
	case *ast.Ellipsis:
		// The last parameter of a variadic function type.
		return t.Elt != nil && isGoTypeExpression(t.Elt)
	case *ast.StructType:
		return areGoTypeFields(t.Fields)
	case *ast.InterfaceType:
		if t.Methods == nil {
			return true
		}
		for _, field := range t.Methods.List {
			if field.Tag != nil || !isGoTypeElement(field.Type) {
				return false
			}
		}
		return true
	case *ast.IndexExpr:
		// Generic[T]
		return isGoTypeExpression(t.X) && isGoTypeExpression(t.Index)
	case *ast.IndexListExpr:
		// Generic[K, V]
		return isGoTypeExpression(t.X) && !slices.ContainsFunc(t.Indices, func(index ast.Expr) bool {
			return !isGoTypeExpression(index)
		})
	}
	return false
}

// areGoTypeFields reports whether the fields of a struct type, or the
// parameters or results of a function type, are all of a type, and have no
// tag.
func areGoTypeFields(fields *ast.FieldList) bool {
	if fields == nil {
		return true
	}
	for _, field := range fields.List {
		if field.Tag != nil || !isGoTypeExpression(field.Type) {
			return false
		}
	}
	return true
}

// isGoTypeElement reports whether an element of an interface type is a
// method, an embedded type, or a union of types such as ~int | ~string.
func isGoTypeElement(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.UnaryExpr:
		return t.Op == token.TILDE && isGoTypeExpression(t.X)
	case *ast.BinaryExpr:
		return t.Op == token.OR && isGoTypeElement(t.X) && isGoTypeElement(t.Y)
	}
	return isGoTypeExpression(expr)
}

// isGoConstantExpression reports whether the length of an array type can be
// written into the generated source: any expression without a function
// literal in it. Whether the expression is the constant an array's length
// has to be, such as 16, 1e3, -pkg.Size or len(pkg.Table), is the compiler's
// to say, and it is never evaluated when the program runs. A function
// literal is kept out all the same, so that no x-go-type has statements in
// it.
func isGoConstantExpression(expr ast.Expr) bool {
	constant := true
	ast.Inspect(expr, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			constant = false
		}
		return constant
	})
	return constant
}

// checkGoImportName reports an error unless value can be the name of an
// import: nothing, the dot of a dot-import, or an identifier (the blank
// identifier included).
func checkGoImportName(value, what string) error {
	if value == "" || value == "." {
		return nil
	}
	return checkGoIdentifier(value, what)
}

// checkStructTagKey reports an error unless key can be the key of a struct
// tag. Keys are separated by spaces and end at a colon, so a key is not
// empty and has no space, colon, quote, back quote or control character.
func checkStructTagKey(key, what string) error {
	if key == "" {
		return fmt.Errorf("%s may not be empty", what)
	}
	for _, r := range key {
		if r == '"' || r == '`' || r == ':' || r == ' ' || unicode.IsControl(r) {
			return fmt.Errorf("%s may not contain %s: %q", what, describeRune(r), key)
		}
	}
	return nil
}

// responseKeyRE matches the response keys OpenAPI allows: a status code, a
// range such as 2XX, or default.
var responseKeyRE = regexp.MustCompile(`^(default|[1-5]XX|[1-9][0-9][0-9])$`)

// checkResponseKey reports an error unless key is one of the forms OpenAPI
// defines for the key of a response. The key becomes part of type names
// and, in the client, the right-hand side of a status comparison
// (`rsp.StatusCode == 200`).
func checkResponseKey(key, what string) error {
	if !responseKeyRE.MatchString(key) {
		return fmt.Errorf("%s must be a three-digit status code, a range such as 2XX, or default: %q", what, key)
	}
	return nil
}

// httpMethodRE matches an HTTP method: a token of RFC 9110. HTTP sets no
// other limit on a method, and neither does the generator.
var httpMethodRE = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// checkHTTPMethod reports an error unless method can be the method of an
// HTTP request. The fixed fields of a path item always give one, but a key
// of additionalOperations is any text the document has there. The method is
// written into line comments as it is, besides the string literals of the
// route registration and of the request a client builds.
func checkHTTPMethod(method, what string) error {
	if !httpMethodRE.MatchString(method) {
		return fmt.Errorf("%s must be an HTTP method, which has only letters, digits and the characters !#$%%&'*+-.^_`|~ in it: %q", what, method)
	}
	return nil
}

// pathItemMethods are the methods the Path Item Object of OpenAPI has a
// field of their own for. CONNECT is not among them: OpenAPI has no such
// field, so additionalOperations is where a document declares it.
var pathItemMethods = []string{"GET", "PUT", "POST", "DELETE", "OPTIONS", "HEAD", "PATCH", "TRACE", "QUERY"}

// checkAdditionalOperation reports an error unless method can be a key of
// the additionalOperations of a path item, a webhook or a callback, which
// where names: an HTTP method, and not one of those the path item has a
// field for. OpenAPI does not allow the latter, and the operation under the
// key is dropped without notice when the field is set too.
//
// HTTP methods are case-sensitive, and the key is the method as it is sent,
// so `post` is a method of its own and is accepted.
func checkAdditionalOperation(method, where string) error {
	if err := checkHTTPMethod(method, "additionalOperations key in "+where); err != nil {
		return err
	}
	if slices.Contains(pathItemMethods, method) {
		return fmt.Errorf("additionalOperations in %s may not declare %s: the path item has a %q field for %s operations",
			where, method, strings.ToLower(method), method)
	}
	return nil
}

// checkDiscriminatorPropertyName reports an error if the generated code
// cannot read a discriminator property of this name. A union finds its
// discriminator by decoding into a struct whose field has the name in its
// json tag, and encoding/json does not accept a backslash in a tag's name:
// it falls back to the name of the field, and the discriminator the union
// has just been given would read as missing.
func checkDiscriminatorPropertyName(name, what string) error {
	if strings.Contains(name, `\`) {
		return fmt.Errorf("%s may not contain a backslash, which encoding/json does not accept in the name of a struct tag: %q", what, name)
	}
	return nil
}

// checkNoControlCharacters reports an error if value has a control
// character, a line break for one, in it.
func checkNoControlCharacters(value, what string) error {
	for _, r := range value {
		if unicode.IsControl(r) {
			return fmt.Errorf("%s may not contain %s: %q", what, describeRune(r), value)
		}
	}
	return nil
}
