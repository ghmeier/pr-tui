package workflows

import "testing"

func TestNewProviderBuildsTheRegisteredProvider(t *testing.T) {
	expected := newFakeProvider()
	registerTestProvider(t, "fake", func() (Provider, error) { return expected, nil })

	provider, err := newProvider("fake")

	if err != nil || provider != Provider(expected) {
		t.Fatalf("provider = %v, error = %v", provider, err)
	}
}
