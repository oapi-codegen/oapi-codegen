package matrixv1anyofopenenum

// From issue #2412. An anyOf of a string and the same string with an enum is
// the string itself: Subject is an alias of string, so each is assignable to
// the other without a conversion, and the constants for the known values are
// plain strings. This fails to compile otherwise.
var (
	_ Subject = "any other string"
	_ string  = Subject("")
	_ string  = SubjectManual
	_ Subject = SubjectApi
)

// The same holds where the list is inline, here as a property.
var (
	_ *string = InlineHolder{}.One
	_ string  = InlineHolderOneManual
)
