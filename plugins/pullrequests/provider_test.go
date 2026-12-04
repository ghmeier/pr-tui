package pullrequests

import (
	"errors"
	"testing"
)

// registerTestProvider makes a provider selectable for one test.
func registerTestProvider(t *testing.T, name string, factory ProviderFactory) {
	t.Helper()
	RegisterProvider(name, factory)
	t.Cleanup(func() { providers.Unregister(name) })
}

func TestNewProviderBuildsTheRegisteredProviderWithTheSectionDecoder(t *testing.T) {
	expected := newFakeProvider()
	var decoderGiven SectionDecoder
	registerTestProvider(t, "fake", func(decodeSection SectionDecoder) (Provider, error) {
		decoderGiven = decodeSection
		return expected, nil
	})
	decode := func(string, any) error { return nil }

	provider, err := NewProvider("fake", decode)

	if err != nil || provider != Provider(expected) || decoderGiven == nil {
		t.Fatalf("provider = %v, err = %v, decoder given = %v", provider, err, decoderGiven != nil)
	}
}

func TestNewProviderPassesTheFactoryFailureThrough(t *testing.T) {
	registerTestProvider(t, "fake", func(SectionDecoder) (Provider, error) { return nil, errorForTests })

	_, err := NewProvider("fake", nil)

	if !errors.Is(err, errorForTests) {
		t.Fatalf("error = %v", err)
	}
}
