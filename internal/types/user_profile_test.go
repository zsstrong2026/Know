package types

import "testing"

func TestProfileFacetCatalogIsWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range ProfileFacetCatalog {
		if s.Key == "" || s.Name == "" {
			t.Fatalf("facet spec must have key and name: %+v", s)
		}
		if !ProfileDomainValid(s.Domain) {
			t.Fatalf("facet %s has invalid domain %q", s.Key, s.Domain)
		}
		if seen[s.Key] {
			t.Fatalf("duplicate facet key: %s", s.Key)
		}
		seen[s.Key] = true
	}
}

func TestProfileFacetCatalogHasThreeDomains(t *testing.T) {
	for _, d := range []string{ProfileDomainPerson, ProfileDomainWork, ProfileDomainResource} {
		if len(ProfileFacetsByDomain(d)) == 0 {
			t.Fatalf("domain %q must have at least one facet", d)
		}
	}
}

func TestProfileFacetCatalogHasInterestsFacet(t *testing.T) {
	spec, ok := LookupFacetSpec("persona.interests")
	if !ok {
		t.Fatal("persona.interests must be registered")
	}
	if spec.Name != "兴趣与生活" || spec.Domain != ProfileDomainPerson || spec.ValueShape != "list" {
		t.Fatalf("unexpected interests spec: %+v", spec)
	}
}

func TestLookupFacetSpecRejectsUnknown(t *testing.T) {
	if _, ok := LookupFacetSpec("trait.iq"); ok {
		t.Fatal("unknown key must not resolve")
	}
	if s, ok := LookupFacetSpec("habit.schedule"); !ok || s.Name == "" {
		t.Fatal("habit.schedule must resolve with a name")
	}
}

func TestProfileFacetStatusFor(t *testing.T) {
	cases := []struct {
		conf float64
		want string
	}{
		{0.9, ProfileStatusActive},
		{ProfileConfidenceActive, ProfileStatusActive},
		{0.6, ProfileStatusPending},
		{ProfileConfidenceDiscard, ProfileStatusPending},
		{0.39, ""},
	}
	for _, c := range cases {
		if got := ProfileFacetStatusFor(c.conf); got != c.want {
			t.Fatalf("conf %v: got %q want %q", c.conf, got, c.want)
		}
	}
}
