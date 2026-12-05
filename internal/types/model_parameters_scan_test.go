package types

import "testing"

func TestModelParametersScanSQLiteText(t *testing.T) {
	const value = `{"base_url":"https://provider.example/v1","provider":"openai"}`
	for _, input := range []any{value, []byte(value)} {
		var params ModelParameters
		if err := params.Scan(input); err != nil {
			t.Fatal(err)
		}
		if params.BaseURL != "https://provider.example/v1" || params.Provider != "openai" {
			t.Fatalf("model connection fields not populated for %T", input)
		}
	}
}
