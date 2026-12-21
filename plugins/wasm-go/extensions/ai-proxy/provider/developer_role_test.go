package provider

import (
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func allocatedBytes(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func buildLargeMessagesBody(messageCount, developerIndex int) []byte {
	var b strings.Builder
	b.Grow(messageCount * 40)
	b.WriteString(`{"model":"qwen3","stream":false,"messages":[`)
	for i := 0; i < messageCount; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		if i == developerIndex {
			b.WriteString(`{"role":"developer","content":"hello"}`)
		} else {
			b.WriteString(`{"role":"user","content":"hello"}`)
		}
	}
	b.WriteString(`]}`)
	return []byte(b.String())
}

func TestConvertDeveloperRoleToSystem(t *testing.T) {
	t.Run("no_developer_role_returns_input_slice", func(t *testing.T) {
		body := []byte(`{"model":"qwen3","messages":[{"role":"system","content":"rules"},{"role":"user","content":"hello"}]}`)

		got, err := convertDeveloperRoleToSystem(body)
		require.NoError(t, err)
		assert.Equal(t, body, got)
		assert.Equal(t, reflect.ValueOf(body).Pointer(), reflect.ValueOf(got).Pointer())
	})

	t.Run("converts_developer_roles_only", func(t *testing.T) {
		body := []byte(`{"model":"qwen3","messages":[{"role":"developer","content":"rules"},{"role":"user","content":"hello"},{"role":"developer","content":"more rules"}]}`)

		got, err := convertDeveloperRoleToSystem(body)
		require.NoError(t, err)
		assert.Equal(t, "system", gjson.GetBytes(got, "messages.0.role").String())
		assert.Equal(t, "rules", gjson.GetBytes(got, "messages.0.content").String())
		assert.Equal(t, "user", gjson.GetBytes(got, "messages.1.role").String())
		assert.Equal(t, "hello", gjson.GetBytes(got, "messages.1.content").String())
		assert.Equal(t, "system", gjson.GetBytes(got, "messages.2.role").String())
		assert.Equal(t, "more rules", gjson.GetBytes(got, "messages.2.content").String())
	})

	t.Run("preserves_other_request_fields", func(t *testing.T) {
		body := []byte(`{"model":"qwen3","stream":false,"x_custom":{"a":1},"messages":[{"role":"developer","content":"rules"}]}`)

		got, err := convertDeveloperRoleToSystem(body)
		require.NoError(t, err)
		assert.Equal(t, "qwen3", gjson.GetBytes(got, "model").String())
		assert.False(t, gjson.GetBytes(got, "stream").Bool())
		assert.Equal(t, int64(1), gjson.GetBytes(got, "x_custom.a").Int())
		assert.Equal(t, "system", gjson.GetBytes(got, "messages.0.role").String())
	})

	t.Run("ignores_non_array_messages", func(t *testing.T) {
		body := []byte(`{"model":"qwen3","messages":"not-an-array"}`)

		got, err := convertDeveloperRoleToSystem(body)
		require.NoError(t, err)
		assert.Equal(t, body, got)
	})

	t.Run("large_messages_body_without_developer_role_does_not_copy_messages", func(t *testing.T) {
		const messageCount = 50000
		body := buildLargeMessagesBody(messageCount, -1)

		var got []byte
		var err error
		allocs := allocatedBytes(func() {
			got, err = convertDeveloperRoleToSystem(body)
		})
		require.NoError(t, err)
		assert.Equal(t, reflect.ValueOf(body).Pointer(), reflect.ValueOf(got).Pointer())
		// Copying the matched messages array would allocate roughly len(body) bytes.
		assert.Less(t, allocs, uint64(len(body)/100))
	})

	t.Run("large_messages_body_converts_developer_role", func(t *testing.T) {
		const messageCount = 50000
		const developerIndex = 25000
		body := buildLargeMessagesBody(messageCount, developerIndex)

		got, err := convertDeveloperRoleToSystem(body)
		require.NoError(t, err)
		assert.Equal(t, "system", gjson.GetBytes(got, "messages.25000.role").String())
		assert.Equal(t, "hello", gjson.GetBytes(got, "messages.25000.content").String())
		assert.Equal(t, "user", gjson.GetBytes(got, "messages.24999.role").String())
		assert.Equal(t, "user", gjson.GetBytes(got, "messages.25001.role").String())
		assert.Equal(t, int64(messageCount), gjson.GetBytes(got, "messages.#").Int())
	})
}
