package testdb

import "testing"

func TestParseURL(t *testing.T) {
	tests := map[string]bool{
		"postgres://u:p@localhost:5432/postgres?sslmode=disable": true,
		"postgresql://u:p@127.0.0.1/postgres":                    true,
		"postgres://u:p@[::1]:5432/postgres":                     true,
		"postgres://u:p@db.example.com:5432/automax":             false,
		"postgres://u:p@10.0.0.5/automax":                        false,
		"postgres://u:p@localhost.example.com/automax":           false,
		"postgres://u:p@localhost,db.example.com/automax":        false,
		"postgres://u:p@localhost/automax?host=db.example.com":   false,
		"postgres:///automax":                                    false,
		"host=localhost user=u dbname=automax":                   false,
	}
	for raw, want := range tests {
		if _, err := parseURL(raw); (err == nil) != want {
			t.Errorf("parseURL(%q) error = %v, want accepted = %v", raw, err, want)
		}
	}
}
