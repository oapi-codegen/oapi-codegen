package matrixv3anyofopenenumnullablemember

// From issue #2412. A nullable member keeps the list a union: Subject holds
// the JSON value, null included, with an accessor for each member, and the
// enum member keeps a type of its own. This fails to compile otherwise.
var (
	_ func() (Subject0, error) = Subject{}.AsSubject0
	_ func() (Subject1, error) = Subject{}.AsSubject1
	_ Subject1                 = Subject1Manual
)
