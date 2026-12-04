package platform

import "testing"

// Advanced keys the source type does not declare are judged by name. Private
// keys and service-account credentials must count as secret.
func TestSourceConfigFieldSecretCoversUndeclaredKeys(t *testing.T) {
	for _, key := range []string{"Password", "SSL Client Key Content", "Credential JSON", "api_key", "Access Key", "Auth Token"} {
		if !SourceConfigFieldSecret(key, nil) {
			t.Errorf("%q must be secret", key)
		}
	}
	for _, key := range []string{"SSL Mode", "SSL CA Content", "Port", "Search Path", "Primary Key Column"} {
		if SourceConfigFieldSecret(key, nil) {
			t.Errorf("%q must stay readable", key)
		}
	}
}
