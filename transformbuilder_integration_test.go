//go:build integration

package postgrest

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIntegration_Order(t *testing.T) {
	type usersQuery = *FilterBuilder[[]row]

	tests := []struct {
		name  string
		order func(q usersQuery) *TransformBuilder[[]row]
		want  []string
	}{
		{"Ascending by default", func(q usersQuery) *TransformBuilder[[]row] {
			return q.Order("username", nil)
		}, []string{"acupofjose", "awailas", "dragarcia", "kiwicopple", "supabot"}},
		{"Two columns", func(q usersQuery) *TransformBuilder[[]row] {
			return q.Order("status", &OrderOptions{Ascending: true}).Order("username", &OrderOptions{Ascending: false})
		}, []string{"supabot", "dragarcia", "awailas", "kiwicopple", "acupofjose"}},
		{"Range", func(q usersQuery) *TransformBuilder[[]row] {
			return q.Order("username", nil).Range(1, 2, nil)
		}, []string{"awailas", "dragarcia"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query := testClient.From("users").Select("username", nil)
			response, err := tt.order(query).Execute(context.Background())

			requireSuccess(t, response, err)
			assert.Equal(t, tt.want, usernames(response.Data))
		})
	}
}

func TestIntegration_OrderNulls(t *testing.T) {
	named := uniqueUsername(t, "named")
	unnamed := uniqueUsername(t, "unnamed")
	insertUsers(t, row{"username": named, "favorite_name": named}, row{"username": unnamed})

	// Both cases are the opposite of what Postgres does by default.
	tests := []struct {
		name       string
		ascending  bool
		nullsFirst bool
		want       []string
	}{
		{"Ascending with nulls first", true, true, []string{unnamed, named}},
		{"Descending with nulls last", false, false, []string{named, unnamed}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response, err := testClient.
				From("users").
				Select("username", nil).
				In("username", []interface{}{named, unnamed}).
				Order("favorite_name", &OrderOptions{Ascending: tt.ascending, NullsFirst: &tt.nullsFirst}).
				Execute(context.Background())

			requireSuccess(t, response, err)
			assert.Equal(t, tt.want, usernames(response.Data))
		})
	}
}

func TestIntegration_ReferencedTable(t *testing.T) {
	type usersQuery = *FilterBuilder[[]row]
	first, second := row{"id": float64(1)}, row{"id": float64(2)}

	tests := []struct {
		name      string
		transform func(q usersQuery) *Builder[[]row]
		want      []interface{}
	}{
		{"Order", func(q usersQuery) *Builder[[]row] {
			return q.Order("id", &OrderOptions{ReferencedTable: "messages"}).Builder
		}, []interface{}{second, first}},
		{"Limit", func(q usersQuery) *Builder[[]row] {
			return q.Order("id", &OrderOptions{ReferencedTable: "messages"}).
				Limit(1, &LimitOptions{ReferencedTable: "messages"}).Builder
		}, []interface{}{second}},
		{"Range with the first row", func(q usersQuery) *Builder[[]row] {
			return q.Order("id", &OrderOptions{ReferencedTable: "messages"}).
				Range(0, 0, &RangeOptions{ReferencedTable: "messages"}).Builder
		}, []interface{}{second}},
		{"Range with the last row", func(q usersQuery) *Builder[[]row] {
			return q.Order("id", &OrderOptions{ReferencedTable: "messages"}).
				Range(1, 1, &RangeOptions{ReferencedTable: "messages"}).Builder
		}, []interface{}{first}},
		{"Or", func(q usersQuery) *Builder[[]row] {
			return q.Or("id.eq.2,id.eq.99", &OrOptions{ReferencedTable: "messages"}).Builder
		}, []interface{}{second}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query := testClient.From("users").Select("messages(id)", nil).Eq("username", "supabot")
			response, err := tt.transform(query).Execute(context.Background())

			requireSuccess(t, response, err)
			assert.Equal(t, []row{{"messages": tt.want}}, response.Data)
		})
	}
}

func TestIntegration_SingleRowCount(t *testing.T) {
	ctx := context.Background()

	t.Run("Single returns an error without exactly one row", func(t *testing.T) {
		for _, pattern := range []string{uniqueUsername(t, "missing"), "%"} {
			_, err := testClient.From("users").Select("username", nil).Like("username", pattern).Single().Execute(ctx)

			var postgrestErr *PostgrestError
			require.ErrorAs(t, err, &postgrestErr)
			assert.Equal(t, "PGRST116", postgrestErr.Code)
		}
	})

	t.Run("MaybeSingle accepts no rows", func(t *testing.T) {
		response, err := testClient.From("users").Select("username", nil).Eq("username", uniqueUsername(t, "missing")).MaybeSingle().Execute(ctx)

		requireSuccess(t, response, err)
		assert.Empty(t, response.Data)
	})

	t.Run("MaybeSingle rejects multiple rows", func(t *testing.T) {
		response, err := testClient.From("users").Select("username", nil).MaybeSingle().Execute(ctx)

		require.NoError(t, err)
		assert.Equal(t, http.StatusNotAcceptable, response.Status)
		require.NotNil(t, response.Error)
		assert.Equal(t, "PGRST116", response.Error.Code)
	})

	t.Run("MaybeSingle after an update", func(t *testing.T) {
		username := uniqueUsername(t, "maybe_single")
		insertUsers(t, row{"username": username, "status": "ONLINE"})
		update := func(username string) *Builder[interface{}] {
			return testClient.
				From("users").
				Update(row{"status": "OFFLINE"}, nil).
				Eq("username", username).
				Select("status").
				MaybeSingle()
		}

		found, err := update(username).Execute(ctx)
		requireSuccess(t, found, err)
		assert.Equal(t, row{"status": "OFFLINE"}, found.Data)

		missing, err := update(username + "_missing").Execute(ctx)
		requireSuccess(t, missing, err)
		assert.Nil(t, missing.Data)
	})
}

func TestIntegration_CSV(t *testing.T) {
	response, err := testClient.
		From("users").
		Select("username, status", nil).
		Order("username", nil).
		Limit(2, nil).
		CSV().
		Execute(context.Background())

	requireSuccess(t, response, err)
	assert.Equal(t, "username,status\nacupofjose,OFFLINE\nawailas,ONLINE", response.Data)
}

func TestIntegration_Explain(t *testing.T) {
	explain := func(t *testing.T, opts *ExplainOptions) row {
		t.Helper()
		response, err := testClient.From("users").Select("*", nil).Limit(1, nil).Explain(opts).Execute(context.Background())
		requireSuccess(t, response, err)

		plans, ok := response.Data.([]interface{})
		require.True(t, ok, "unexpected data: %v", response.Data)
		require.Len(t, plans, 1)
		plan, ok := plans[0].(row)
		require.True(t, ok, "unexpected plan: %v", plans[0])
		return plan
	}

	t.Run("Plan only", func(t *testing.T) {
		plan := explain(t, &ExplainOptions{Format: "json"})

		assert.Contains(t, plan, "Plan")
		assert.NotContains(t, plan, "Execution Time")
	})

	t.Run("Several options", func(t *testing.T) {
		plan := explain(t, &ExplainOptions{Format: "json", Analyze: true, Verbose: true, Buffers: true})

		assert.Contains(t, plan, "Execution Time")
		assert.Contains(t, plan["Plan"], "Output")
		assert.Contains(t, plan["Plan"], "Shared Hit Blocks")
	})
}

func TestIntegration_Rollback(t *testing.T) {
	username := uniqueUsername(t, "rollback")
	insertUsers(t, row{"username": username})

	response, err := testClient.
		From("users").
		Delete(nil).
		Eq("username", username).
		Select("username").
		Order("username", nil).
		Rollback().
		Execute(context.Background())

	requireSuccess(t, response, err)
	assert.Equal(t, []interface{}{row{"username": username}}, response.Data)
	assert.NotNil(t, savedUser(t, username, "username"))
}

func TestIntegration_MaxAffected(t *testing.T) {
	first := uniqueUsername(t, "first")
	second := uniqueUsername(t, "second")
	insertUsers(t, row{"username": first}, row{"username": second})
	deleteBoth := func(maxAffected int) (*PostgrestResponse[interface{}], error) {
		return testClient.
			From("users").
			Delete(nil).
			In("username", []interface{}{first, second}).
			Order("username", nil).
			MaxAffected(maxAffected).
			Execute(context.Background())
	}

	response, err := deleteBoth(1)
	require.NoError(t, err)
	require.NotNil(t, response.Error)
	assert.Equal(t, "PGRST124", response.Error.Code)
	assert.NotNil(t, savedUser(t, first, "username"))
	assert.NotNil(t, savedUser(t, second, "username"))

	response, err = deleteBoth(2)
	requireSuccess(t, response, err)
	assert.Nil(t, savedUser(t, first, "username"))
	assert.Nil(t, savedUser(t, second, "username"))
}
