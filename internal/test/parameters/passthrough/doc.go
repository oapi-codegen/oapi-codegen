// Package parameterspassthrough is a regression fixture for component
// parameters that carry a non-JSON `content` (issue #2731).
//
// Such a parameter is read as a plain string from the request, but a $ref to
// it gives the field a named type (`type Note string`). The generated server
// then assigned the raw string to `*Note`, and the client passed `*Note` where
// a string was expected, so the code did not compile. Both directions now
// convert explicitly.
//
// The generated file compiling as part of this package is the guard.
package parameterspassthrough
