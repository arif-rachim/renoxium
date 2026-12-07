package web

import "testing"

func TestJoinPhone(t *testing.T) {
	for _, c := range []struct{ iso, number, want string }{
		{"AE", "509018075", "+971509018075"},
		{"AE", "0509018075", "+971509018075"}, // the leading 0 is dropped
		{"AE", "050 901-8075", "+971509018075"},
		{"ID", "0812 3456 789", "+628123456789"},
		{"SA", "+971 50 901 8075", "+971 50 901 8075"}, // typed in full: kept
		{"AE", "00966501234567", "00966501234567"},
		{"", "0501234567", "0501234567"}, // no country: left to Identify
		{"AE", "abc", "abc"},
		{"AE", "", ""},
	} {
		if got := joinPhone(c.iso, c.number); got != c.want {
			t.Errorf("joinPhone(%q, %q) = %q, want %q", c.iso, c.number, got, c.want)
		}
	}
}

func TestCountryFlag(t *testing.T) {
	if f := (country{ISO: "AE"}).Flag(); f != "🇦🇪" {
		t.Errorf("flag %q", f)
	}
}

func TestSignInCountriesFollowAllowList(t *testing.T) {
	s := &Site{}
	if len(s.signInCountries()) != len(allCountries) || s.defaultCountry() != "AE" {
		t.Fatalf("no allow list: %d countries, default %s", len(s.signInCountries()), s.defaultCountry())
	}
	s.SignIn.Countries = []string{"966", "971", "+62"}
	cs := s.signInCountries()
	if len(cs) != 3 || cs[0].ISO != "ID" || cs[1].ISO != "SA" || cs[2].ISO != "AE" {
		t.Fatalf("allowed: %+v", cs)
	}
	if s.defaultCountry() != "SA" {
		t.Fatalf("default %s", s.defaultCountry())
	}
}
