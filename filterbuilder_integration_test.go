//go:build integration

package postgrest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIntegration_FilterOperators(t *testing.T) {
	type usersQuery = *FilterBuilder[[]row]

	tests := []struct {
		name   string
		filter func(q usersQuery) usersQuery
		want   []string
	}{
		{"Neq", func(q usersQuery) usersQuery {
			return q.Neq("status", "ONLINE")
		}, []string{"kiwicopple", "acupofjose"}},
		{"Gt", func(q usersQuery) usersQuery {
			return q.Gt("username", "kiwicopple")
		}, []string{"supabot"}},
		{"Gte", func(q usersQuery) usersQuery {
			return q.Gte("username", "kiwicopple")
		}, []string{"kiwicopple", "supabot"}},
		{"Lt", func(q usersQuery) usersQuery {
			return q.Lt("username", "awailas")
		}, []string{"acupofjose"}},
		{"Lte", func(q usersQuery) usersQuery {
			return q.Lte("username", "awailas")
		}, []string{"acupofjose", "awailas"}},
		{"Same column twice", func(q usersQuery) usersQuery {
			return q.Gte("username", "b").Lt("username", "l")
		}, []string{"dragarcia", "kiwicopple"}},
		{"Filter", func(q usersQuery) usersQuery {
			return q.Filter("age_range", "ov", "[2,25)")
		}, []string{"dragarcia"}},
		{"Match", func(q usersQuery) usersQuery {
			return q.Match(row{"status": "ONLINE", "age_range": "[25,35)"})
		}, []string{"awailas"}},

		{"Like is case-sensitive", func(q usersQuery) usersQuery {
			return q.Like("username", "SUPA%")
		}, nil},
		{"LikeAllOf", func(q usersQuery) usersQuery {
			return q.LikeAllOf("username", []string{"%a%", "%o%"})
		}, []string{"supabot", "acupofjose"}},
		{"LikeAnyOf", func(q usersQuery) usersQuery {
			return q.LikeAnyOf("username", []string{"supa%", "kiwi%"})
		}, []string{"supabot", "kiwicopple"}},
		{"Ilike", func(q usersQuery) usersQuery {
			return q.Ilike("username", "SUPA%")
		}, []string{"supabot"}},
		{"IlikeAllOf", func(q usersQuery) usersQuery {
			return q.IlikeAllOf("username", []string{"%A%", "%O%"})
		}, []string{"supabot", "acupofjose"}},
		{"IlikeAnyOf", func(q usersQuery) usersQuery {
			return q.IlikeAnyOf("username", []string{"SUPA%", "KIWI%"})
		}, []string{"supabot", "kiwicopple"}},

		{"Is null", func(q usersQuery) usersQuery {
			return q.Is("age_range", "null")
		}, nil},
		{"Not with Is null", func(q usersQuery) usersQuery {
			return q.Not("age_range", "is", "null").Eq("status", "OFFLINE")
		}, []string{"kiwicopple", "acupofjose"}},
		{"Not with In", func(q usersQuery) usersQuery {
			return q.Not("username", "in", "(supabot,kiwicopple)")
		}, []string{"awailas", "acupofjose", "dragarcia"}},
		{"Or", func(q usersQuery) usersQuery {
			return q.Or("status.eq.OFFLINE,username.eq.supabot", nil)
		}, []string{"kiwicopple", "acupofjose", "supabot"}},

		{"Contains range", func(q usersQuery) usersQuery {
			return q.Contains("age_range", "[29,31)")
		}, []string{"kiwicopple", "awailas", "acupofjose"}},
		{"ContainedBy range", func(q usersQuery) usersQuery {
			return q.ContainedBy("age_range", "[1,30)")
		}, []string{"supabot", "dragarcia"}},
		{"Overlaps range", func(q usersQuery) usersQuery {
			return q.Overlaps("age_range", "[2,25)")
		}, []string{"dragarcia"}},
		{"RangeGt", func(q usersQuery) usersQuery {
			return q.RangeGt("age_range", "[2,25)")
		}, []string{"kiwicopple", "awailas", "acupofjose"}},
		{"RangeGte", func(q usersQuery) usersQuery {
			return q.RangeGte("age_range", "[2,25)")
		}, []string{"kiwicopple", "awailas", "acupofjose", "dragarcia"}},
		{"RangeLt", func(q usersQuery) usersQuery {
			return q.RangeLt("age_range", "[2,30)")
		}, []string{"supabot"}},
		{"RangeLte", func(q usersQuery) usersQuery {
			return q.RangeLte("age_range", "[2,30)")
		}, []string{"supabot", "dragarcia"}},
		{"RangeAdjacent", func(q usersQuery) usersQuery {
			return q.RangeAdjacent("age_range", "[2,20)")
		}, []string{"supabot", "dragarcia"}},

		{"TextSearch", func(q usersQuery) usersQuery {
			return q.TextSearch("catchphrase", "fat & cats", &TextSearchOptions{Config: "english"})
		}, []string{"supabot"}},
		{"TextSearch with another config", func(q usersQuery) usersQuery {
			// Unlike "english", "simple" doesn't reduce "cats" to "cat".
			return q.TextSearch("catchphrase", "fat & cats", &TextSearchOptions{Config: "simple"})
		}, nil},
		{"TextSearch without options", func(q usersQuery) usersQuery {
			// These words match with any default_text_search_config.
			return q.TextSearch("catchphrase", "fat & cat", nil)
		}, []string{"supabot"}},
		{"TextSearch plain", func(q usersQuery) usersQuery {
			return q.TextSearch("catchphrase", "fat cat", &TextSearchOptions{Type: "plain"})
		}, []string{"supabot"}},
		{"TextSearch phrase", func(q usersQuery) usersQuery {
			return q.TextSearch("catchphrase", "bat", &TextSearchOptions{Type: "phrase"})
		}, []string{"kiwicopple", "awailas", "acupofjose"}},
		{"TextSearch phrase needs adjacent words", func(q usersQuery) usersQuery {
			// The test data has no word positions, so no words are adjacent.
			return q.TextSearch("catchphrase", "fat cat", &TextSearchOptions{Type: "phrase"})
		}, nil},
		{"TextSearch websearch", func(q usersQuery) usersQuery {
			return q.TextSearch("catchphrase", "fat or cat", &TextSearchOptions{Type: "websearch"})
		}, []string{"supabot", "kiwicopple", "dragarcia"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query := testClient.From("users").Select("username", nil)
			response, err := tt.filter(query).Execute(context.Background())

			requireSuccess(t, response, err)
			assert.ElementsMatch(t, tt.want, usernames(response.Data))
		})
	}

	t.Run("In with reserved characters", func(t *testing.T) {
		message := "Perfection is attained, not when there is nothing more to add, but when there is nothing left to take away."
		response, err := testClient.
			From("messages").
			Select("message", nil).
			In("message", []interface{}{message, "unknown"}).
			Execute(context.Background())

		requireSuccess(t, response, err)
		assert.Equal(t, []row{{"message": message}}, response.Data)
	})
}

func TestIntegration_ArrayAndJSONFilters(t *testing.T) {
	type usersQuery = *FilterBuilder[[]row]

	red := uniqueUsername(t, "red")
	blue := uniqueUsername(t, "blue")
	insertUsers(t,
		row{"username": red, "favorite_numbers": []int{1, 2, 3}, "data": row{"color": "red", "size": 1}},
		row{"username": blue, "favorite_numbers": []int{3, 4}, "data": row{"color": "blue"}},
	)

	tests := []struct {
		name   string
		filter func(q usersQuery) usersQuery
		want   []string
	}{
		{"Contains array", func(q usersQuery) usersQuery {
			return q.Contains("favorite_numbers", []interface{}{1, 3})
		}, []string{red}},
		{"ContainedBy array", func(q usersQuery) usersQuery {
			return q.ContainedBy("favorite_numbers", []interface{}{3, 4, 5})
		}, []string{blue}},
		{"Overlaps array", func(q usersQuery) usersQuery {
			return q.Overlaps("favorite_numbers", []interface{}{3, 5})
		}, []string{red, blue}},
		{"Contains JSON", func(q usersQuery) usersQuery {
			return q.Contains("data", row{"color": "red"})
		}, []string{red}},
		{"ContainedBy JSON", func(q usersQuery) usersQuery {
			return q.ContainedBy("data", row{"color": "blue", "size": 1})
		}, []string{blue}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query := testClient.From("users").Select("username", nil)
			response, err := tt.filter(query).Execute(context.Background())

			requireSuccess(t, response, err)
			assert.ElementsMatch(t, tt.want, usernames(response.Data))
		})
	}
}
