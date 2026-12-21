package provider

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// legacyReplaceByCustomSettings is a copy of the original string-based algorithm,
// kept as an oracle: the byte-chain implementation must stay byte-identical to it.
func legacyReplaceByCustomSettings(body []byte, settings []CustomSetting) ([]byte, error) {
	var err error
	strBody := string(body)
	for _, setting := range settings {
		if !setting.overwrite && gjson.Get(strBody, setting.name).Exists() {
			continue
		}
		strBody, err = sjson.SetRaw(strBody, setting.name, setting.value)
		if err != nil {
			break
		}
	}
	return []byte(strBody), err
}

func TestReplaceByCustomSettings_EmptySettingsZeroCopy(t *testing.T) {
	body := []byte(`{"model":"gpt-4","messages":[{"role":"user","content":"hi"}]}`)

	t.Run("nil_settings", func(t *testing.T) {
		got, err := ReplaceByCustomSettings(body, nil)
		require.NoError(t, err)
		assert.Equal(t, body, got)
		assert.Equal(t, reflect.ValueOf(body).Pointer(), reflect.ValueOf(got).Pointer(),
			"empty settings must return the input slice without copying")
	})

	t.Run("empty_settings_slice", func(t *testing.T) {
		got, err := ReplaceByCustomSettings(body, []CustomSetting{})
		require.NoError(t, err)
		assert.Equal(t, body, got)
		assert.Equal(t, reflect.ValueOf(body).Pointer(), reflect.ValueOf(got).Pointer(),
			"empty settings must return the input slice without copying")
	})
}

func TestReplaceByCustomSettings_MatchesLegacyImplementation(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		settings []CustomSetting
	}{
		{
			name: "overwrite_true_missing_field_adds",
			body: `{"model":"gpt-4"}`,
			settings: []CustomSetting{
				{name: "temperature", value: "0.7", overwrite: true},
			},
		},
		{
			name: "overwrite_true_existing_field_replaces",
			body: `{"model":"gpt-4","temperature":0.1}`,
			settings: []CustomSetting{
				{name: "temperature", value: "0.9", overwrite: true},
			},
		},
		{
			name: "overwrite_false_missing_field_adds",
			body: `{"model":"gpt-4"}`,
			settings: []CustomSetting{
				{name: "temperature", value: "0.7", overwrite: false},
			},
		},
		{
			name: "overwrite_false_existing_field_kept",
			body: `{"model":"gpt-4","temperature":0.1}`,
			settings: []CustomSetting{
				{name: "temperature", value: "0.9", overwrite: false},
			},
		},
		{
			name: "nested_name_overwrite_true",
			body: `{"model":"gpt-4","parameters":{"max_tokens":50}}`,
			settings: []CustomSetting{
				{name: "parameters.max_tokens", value: "128", overwrite: true},
			},
		},
		{
			name: "nested_name_overwrite_false_existing_kept",
			body: `{"model":"gpt-4","parameters":{"max_tokens":50}}`,
			settings: []CustomSetting{
				{name: "parameters.max_tokens", value: "128", overwrite: false},
			},
		},
		{
			name: "multiple_settings_mixed_overwrite",
			body: `{"model":"gpt-4","temperature":0.1}`,
			settings: []CustomSetting{
				{name: "temperature", value: "0.9", overwrite: false},
				{name: "max_tokens", value: "256", overwrite: true},
				{name: "top_p", value: "0.8", overwrite: false},
			},
		},
		{
			name: "raw_non_scalar_json_values_preserved",
			body: `{"model":"gpt-4"}`,
			settings: []CustomSetting{
				{name: "stop", value: `["a","b"]`, overwrite: true},
				{name: "metadata", value: `{"k":"v"}`, overwrite: true},
			},
		},
		{
			name: "empty_path_error_matches_legacy",
			body: `{"model":"gpt-4"}`,
			settings: []CustomSetting{
				{name: "", value: "1", overwrite: true},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, wantErr := legacyReplaceByCustomSettings([]byte(tc.body), tc.settings)
			got, gotErr := ReplaceByCustomSettings([]byte(tc.body), tc.settings)

			if wantErr != nil {
				require.Error(t, gotErr)
				assert.Equal(t, wantErr.Error(), gotErr.Error())
			} else {
				require.NoError(t, gotErr)
			}
			assert.True(t, bytes.Equal(want, got), "want %q, got %q", want, got)
		})
	}
}

func TestReplaceByCustomSettings_OverwriteFalseExistingFieldUnchanged(t *testing.T) {
	body := []byte(`{"model":"gpt-4","temperature":0.1}`)
	got, err := ReplaceByCustomSettings(body, []CustomSetting{
		{name: "temperature", value: "0.9", overwrite: false},
	})
	require.NoError(t, err)
	assert.Equal(t, body, got)
}
