package registry

import (
	"strings"
	"testing"
)

func TestRegistryRegistersLooksUpAndRejectsDuplicatesAndUnknownNames(t *testing.T) {
	registry := New[func() string]("things", "thing provider")
	registry.Register("second", func() string { return "two" })
	registry.Register("first", func() string { return "one" })

	factory, lookupError := registry.Lookup("first")
	_, unknownError := registry.Lookup("third")
	duplicate := recovered(func() { registry.Register("first", func() string { return "again" }) })
	registry.Unregister("first")
	_, afterUnregister := registry.Lookup("first")

	if lookupError != nil || factory() != "one" {
		t.Errorf("lookup error = %v", lookupError)
	}
	if expected := `[things] provider "third" is not supported; supported providers: first, second`; unknownError == nil || unknownError.Error() != expected {
		t.Errorf("unknown error = %v, expected %q", unknownError, expected)
	}
	if expected := `thing provider "first" is registered twice`; duplicate != expected {
		t.Errorf("duplicate panic = %q, expected %q", duplicate, expected)
	}
	if afterUnregister == nil || !strings.Contains(afterUnregister.Error(), "supported providers: second") {
		t.Errorf("error after unregister = %v", afterUnregister)
	}
}

func recovered(action func()) (message any) {
	defer func() { message = recover() }()
	action()
	return nil
}
