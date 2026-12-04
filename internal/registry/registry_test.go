package registry

import "testing"

func newThings() *Registry[func() string] {
	registry := New[func() string]("things", "thing provider")
	registry.Register("second", func() string { return "two" })
	registry.Register("first", func() string { return "one" })
	return registry
}

func TestLookupReturnsTheFactoryRegisteredUnderTheName(t *testing.T) {
	registry := newThings()

	factory, err := registry.Lookup("first")

	if err != nil || factory() != "one" {
		t.Fatalf("error = %v, factory built %q, expected %q", err, factory(), "one")
	}
}

func TestLookupOfAnUnknownNameNamesTheTableAndListsTheRegisteredNamesSorted(t *testing.T) {
	registry := newThings()

	_, err := registry.Lookup("third")

	expected := `[things] provider "third" is not supported; supported providers: first, second`
	if err == nil || err.Error() != expected {
		t.Fatalf("error = %v, expected %q", err, expected)
	}
}

func TestRegisteringANameTwicePanicsNamingTheKindAndTheName(t *testing.T) {
	registry := newThings()

	message := recovered(func() { registry.Register("first", func() string { return "again" }) })

	expected := `thing provider "first" is registered twice`
	if message != expected {
		t.Fatalf("panic = %q, expected %q", message, expected)
	}
}

func TestUnregisterFreesTheNameForAnotherFactory(t *testing.T) {
	registry := newThings()

	registry.Unregister("first")
	registry.Register("first", func() string { return "again" })

	factory, err := registry.Lookup("first")
	if err != nil || factory() != "again" {
		t.Fatalf("error = %v, factory built %q, expected %q", err, factory(), "again")
	}
}

func recovered(action func()) (message any) {
	defer func() { message = recover() }()
	action()
	return nil
}
