package main

import (
	"os"
	"testing"
)

func TestParsePassphrase(t *testing.T) {
	cases := map[string]string{
		` <Attr name="GameTelemetryEnabled" value="1"/>` + "\r\n" + ` <Attr name="GameTelemetryPassphrase" value="alpha-bravo-charlie"/>`: "alpha-bravo-charlie",
		`<Attr value="a &amp; b" name="GameTelemetryPassphrase" />`:                                                                       "a & b",
		`<Attr name="GameTelemetryEnabled" value="1"/>`:                                                                                    "",
	}
	for in, want := range cases {
		if got := parsePassphrase([]byte(in)); got != want {
			t.Errorf("parsePassphrase(%q) = %q, attendu %q", in, got, want)
		}
	}
}

// Lit le vrai profil si SCTL_TEST_BRANCH pointe vers un dossier de branche (sans afficher la phrase).
func TestProfileReal(t *testing.T) {
	d := os.Getenv("SCTL_TEST_BRANCH")
	if d == "" {
		t.Skip("SCTL_TEST_BRANCH non défini")
	}
	p := profilePassphrase(d)
	if p == "" {
		t.Fatalf("aucune phrase de passe lue dans %s", profileFile(d))
	}
	t.Logf("phrase lue : %d caractères", len(p))
}