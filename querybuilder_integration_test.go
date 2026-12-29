//go:build integration

package postgrest

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIntegration_SelectOptions(t *testing.T) {
	ctx := context.Background()

	t.Run("Renamed column with a quoted name", func(t *testing.T) {
		response, err := testClient.
			From("users").
			Select(`"display name":username, status`, nil).
			Eq("username", "supabot").
			Execute(ctx)

		requireSuccess(t, response, err)
		assert.Equal(t, []row{{"display name": "supabot", "status": "ONLINE"}}, response.Data)
	})

	t.Run("Exact count includes rows beyond the limit", func(t *testing.T) {
		response, err := testClient.
			From("users").
			Select("username", &SelectOptions{Count: "exact"}).
			Limit(2, nil).
			Execute(ctx)

		requireSuccess(t, response, err)
		assert.Equal(t, http.StatusPartialContent, response.Status)
		assert.Len(t, response.Data, 2)
		require.NotNil(t, response.Count)
		assert.Equal(t, int64(5), *response.Count)
	})

	for _, count := range []string{"planned", "estimated"} {
		t.Run("Count "+count, func(t *testing.T) {
			response, err := testClient.
				From("users").
				Select("username", &SelectOptions{Count: count}).
				Execute(ctx)

			requireSuccess(t, response, err)
			// The value depends on the statistics of Postgres.
			require.NotNil(t, response.Count)
			assert.Positive(t, *response.Count)
		})
	}

	t.Run("Head returns the count without data", func(t *testing.T) {
		response, err := testClient.
			From("users").
			Select("*", &SelectOptions{Head: true, Count: "exact"}).
			Execute(ctx)

		requireSuccess(t, response, err)
		assert.Empty(t, response.Data)
		require.NotNil(t, response.Count)
		assert.Equal(t, int64(5), *response.Count)
	})
}

func TestIntegration_InsertOptions(t *testing.T) {
	ctx := context.Background()

	t.Run("Without Select returns no data", func(t *testing.T) {
		username := uniqueUsername(t, "no_select")
		response, err := testClient.From("users").Insert(row{"username": username}, nil).Execute(ctx)

		requireSuccess(t, response, err)
		assert.Equal(t, http.StatusCreated, response.Status)
		assert.Nil(t, response.Data)
		assert.Equal(t, row{"username": username}, savedUser(t, username, "username"))
	})

	bulkTests := []struct {
		name          string
		defaultToNull bool
		wantStatus    interface{}
	}{
		{"Bulk insert sets missing values to null", true, nil},
		{"Bulk insert uses column defaults for missing values", false, "ONLINE"},
	}
	for _, tt := range bulkTests {
		t.Run(tt.name, func(t *testing.T) {
			complete := uniqueUsername(t, "complete")
			missing := uniqueUsername(t, "missing")
			users := []row{{"username": complete, "status": "OFFLINE"}, {"username": missing}}

			response, err := testClient.
				From("users").
				Insert(users, &InsertOptions{Count: "exact", DefaultToNull: tt.defaultToNull}).
				Select("username, status").
				Execute(ctx)

			requireSuccess(t, response, err)
			assert.ElementsMatch(t, []interface{}{
				row{"username": complete, "status": "OFFLINE"},
				row{"username": missing, "status": tt.wantStatus},
			}, response.Data)
			require.NotNil(t, response.Count)
			assert.Equal(t, int64(2), *response.Count)
		})
	}

	t.Run("Duplicate returns the Postgres error", func(t *testing.T) {
		response, err := testClient.From("users").Insert(row{"username": "supabot"}, nil).Execute(ctx)

		require.NoError(t, err)
		assert.Equal(t, http.StatusConflict, response.Status)
		require.NotNil(t, response.Error)
		assert.Equal(t, "23505", response.Error.Code)
		assert.Contains(t, response.Error.Message, "users_pkey")
	})
}

func TestIntegration_Upsert(t *testing.T) {
	ctx := context.Background()

	t.Run("Updates an existing row", func(t *testing.T) {
		username := uniqueUsername(t, "merge")
		insertUsers(t, row{"username": username, "status": "ONLINE"})

		response, err := testClient.
			From("users").
			Upsert(row{"username": username, "status": "OFFLINE"}, nil).
			Select("username, status").
			Execute(ctx)

		requireSuccess(t, response, err)
		assert.Equal(t, []interface{}{row{"username": username, "status": "OFFLINE"}}, response.Data)
	})

	t.Run("IgnoreDuplicates keeps the existing row", func(t *testing.T) {
		username := uniqueUsername(t, "ignore")
		insertUsers(t, row{"username": username, "status": "ONLINE"})

		response, err := testClient.
			From("users").
			Upsert(row{"username": username, "status": "OFFLINE"}, &UpsertOptions{IgnoreDuplicates: true}).
			Select("username").
			Execute(ctx)

		requireSuccess(t, response, err)
		assert.Empty(t, response.Data)
		assert.Equal(t, row{"status": "ONLINE"}, savedUser(t, username, "status"))
	})

	t.Run("OnConflict matches another unique column", func(t *testing.T) {
		before := uniqueUsername(t, "before")
		after := uniqueUsername(t, "after")
		insertUsers(t, row{"username": before, "favorite_name": before})

		response, err := testClient.
			From("users").
			Upsert(row{"username": after, "favorite_name": before}, &UpsertOptions{OnConflict: "favorite_name"}).
			Execute(ctx)

		requireSuccess(t, response, err)
		assert.Nil(t, savedUser(t, before, "username"))
		assert.Equal(t, row{"favorite_name": before}, savedUser(t, after, "favorite_name"))
	})

	t.Run("Bulk upsert with column defaults", func(t *testing.T) {
		existing := uniqueUsername(t, "existing")
		added := uniqueUsername(t, "added")
		insertUsers(t, row{"username": existing, "status": "ONLINE"})
		users := []row{{"username": existing, "status": "OFFLINE"}, {"username": added}}

		response, err := testClient.
			From("users").
			Upsert(users, &UpsertOptions{Count: "exact"}).
			Select("username, status").
			Execute(ctx)

		requireSuccess(t, response, err)
		assert.ElementsMatch(t, []interface{}{
			row{"username": existing, "status": "OFFLINE"},
			row{"username": added, "status": "ONLINE"},
		}, response.Data)
		require.NotNil(t, response.Count)
		assert.Equal(t, int64(2), *response.Count)
	})
}

func TestIntegration_UpdateAndDeleteCount(t *testing.T) {
	ctx := context.Background()
	first := uniqueUsername(t, "first")
	second := uniqueUsername(t, "second")
	other := uniqueUsername(t, "other")
	insertUsers(t,
		row{"username": first, "status": "ONLINE"},
		row{"username": second, "status": "ONLINE"},
		row{"username": other, "status": "ONLINE"},
	)
	both := []interface{}{first, second}

	updated, err := testClient.
		From("users").
		Update(row{"status": "OFFLINE"}, &UpdateOptions{Count: "exact"}).
		In("username", both).
		Execute(ctx)

	requireSuccess(t, updated, err)
	assert.Nil(t, updated.Data)
	require.NotNil(t, updated.Count)
	assert.Equal(t, int64(2), *updated.Count)
	assert.Equal(t, row{"status": "OFFLINE"}, savedUser(t, first, "status"))
	assert.Equal(t, row{"status": "ONLINE"}, savedUser(t, other, "status"))

	deleted, err := testClient.
		From("users").
		Delete(&DeleteOptions{Count: "exact"}).
		In("username", both).
		Select("username").
		Execute(ctx)

	requireSuccess(t, deleted, err)
	assert.ElementsMatch(t, []interface{}{row{"username": first}, row{"username": second}}, deleted.Data)
	require.NotNil(t, deleted.Count)
	assert.Equal(t, int64(2), *deleted.Count)
	assert.Nil(t, savedUser(t, first, "username"))
	assert.NotNil(t, savedUser(t, other, "username"))
}
