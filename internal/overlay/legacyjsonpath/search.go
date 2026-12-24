package legacyjsonpath

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"

	"github.com/theory/jsonpath"
	"github.com/theory/jsonpath/registry"
	"github.com/theory/jsonpath/spec"
)

// anchoredSearch is the function that Translate emits instead of search() for
// a regular expression with anchors. RFC 9535 regular expressions are
// I-Regexps (RFC 9485), which have no anchors: search() matches ^ and $ as
// ordinary characters. It is not an RFC 9535 function, and only the parser
// NewParser returns knows it.
const anchoredSearch = "legacy_search"

// NewParser returns a parser for the paths Translate returns.
func NewParser() *jsonpath.Parser {
	reg := registry.New()
	if err := reg.Register(anchoredSearch, spec.FuncLogical, checkSearchArgs, search); err != nil {
		panic(err) // only possible if the name is already taken
	}
	return jsonpath.NewParser(jsonpath.WithRegistry(reg))
}

func checkSearchArgs(args []spec.FuncExprArg) error {
	if len(args) != 2 {
		return fmt.Errorf("expected 2 arguments but found %d", len(args))
	}
	for i, arg := range args {
		if !arg.ConvertsTo(spec.FuncValue) {
			return fmt.Errorf("cannot convert argument %d to Value", i+1)
		}
	}
	return nil
}

// search reports whether a string contains a match of a Go regular
// expression, as =~ did in the previous dialect. Like search(), it is false
// for anything that is not a string.
func search(args []spec.PathValue) spec.PathValue {
	value, ok := stringArg(args[0])
	if !ok {
		return spec.LogicalFalse
	}
	expr, ok := stringArg(args[1])
	if !ok {
		return spec.LogicalFalse
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return spec.LogicalFalse
	}
	return spec.Logical(re.MatchString(value))
}

func stringArg(arg spec.PathValue) (string, bool) {
	v := spec.ValueFrom(arg)
	if v == nil {
		return "", false
	}
	s, ok := v.Value().(string)
	return s, ok
}

// hasAnchor reports whether the regular expression uses ^, $, \A or \z as an
// anchor, rather than escaped or in a character class.
func hasAnchor(expr string) bool {
	re, err := syntax.Parse(expr, syntax.Perl)
	return err == nil && containsAnchor(re)
}

func containsAnchor(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpBeginText, syntax.OpEndText, syntax.OpBeginLine, syntax.OpEndLine:
		return true
	}
	return slices.ContainsFunc(re.Sub, containsAnchor)
}
