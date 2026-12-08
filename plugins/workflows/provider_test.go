package workflows

import "testing"

func TestNewProviderBuildsTheRegisteredProvider(t *testing.T) {
	expected := newFakeProvider()
	registerTestProvider(t, "fake", func([]Repository) (Provider, error) { return expected, nil })

	provider, err := newProvider("fake", nil)

	if err != nil || provider != Provider(expected) {
		t.Fatalf("provider = %v, error = %v", provider, err)
	}
}
