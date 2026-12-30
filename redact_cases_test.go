package telemetry_test

import (
	"encoding/json"
	"os"
	"testing"

	telemetry "github.com/keboola/go-opentelemetry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The file of cases is made to be copied to the PHP opentelemetry-bundle, so that both libraries follow the same rules.
func TestRedactURL_SharedCases(t *testing.T) {
	t.Parallel()

	content, err := os.ReadFile("testdata/url_redaction_cases.json")
	require.NoError(t, err)

	var cases []struct {
		Name   string `json:"name"`
		Before string `json:"before"`
		After  string `json:"after"`
	}
	require.NoError(t, json.Unmarshal(content, &cases))
	require.NotEmpty(t, cases)

	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.After, telemetry.RedactURL(tc.Before))
		})
	}
}
