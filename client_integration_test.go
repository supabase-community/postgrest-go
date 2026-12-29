//go:build integration

package postgrest

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIntegration_Ping(t *testing.T) {
	client := newTestClient()

	assert.True(t, client.Ping())
	assert.NoError(t, client.ClientError)
}

// signToken returns a JWT for the postgres role.
func signToken(secret string) string {
	encode := base64.RawURLEncoding.EncodeToString
	content := encode([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + encode([]byte(`{"role":"postgres"}`))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(content))
	return content + "." + encode(mac.Sum(nil))
}

func TestIntegration_AuthToken(t *testing.T) {
	selectChannels := func(token string) (*PostgrestResponse[[]row], error) {
		return newTestClient().SetAuthToken(token).From("channels").Select("slug", nil).Execute(context.Background())
	}

	t.Run("Valid token", func(t *testing.T) {
		response, err := selectChannels(signToken(jwtSecret))

		requireSuccess(t, response, err)
		assert.Len(t, response.Data, 2)
	})

	t.Run("Token signed with another secret", func(t *testing.T) {
		response, err := selectChannels(signToken("not-the-secret-of-this-postgrest"))

		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, response.Status)
		require.NotNil(t, response.Error)
		assert.Equal(t, "PGRST301", response.Error.Code)
	})
}

func TestIntegration_SwitchSchema(t *testing.T) {
	ctx := context.Background()
	// Each of these users only exists in one of the schemas.
	const publicUser, personalUser = "acupofjose", "leroyjenkins"
	find := func(t *testing.T, client *Client) []string {
		t.Helper()
		response, err := client.
			From("users").
			Select("username", nil).
			In("username", []interface{}{publicUser, personalUser}).
			Execute(ctx)
		requireSuccess(t, response, err)
		return usernames(response.Data)
	}

	t.Run("Schema leaves the original client unchanged", func(t *testing.T) {
		client := newTestClient()

		assert.Equal(t, []string{personalUser}, find(t, client.Schema("personal")))
		assert.Equal(t, []string{publicUser}, find(t, client))
	})

	t.Run("ChangeSchema", func(t *testing.T) {
		client := newTestClient()
		client.ChangeSchema("personal")

		assert.Equal(t, []string{personalUser}, find(t, client))
	})

	t.Run("Rpc", func(t *testing.T) {
		response, err := newTestClient().
			Schema("personal").
			Rpc("get_status", row{"name_param": personalUser}, nil).
			Execute(ctx)

		requireSuccess(t, response, err)
		assert.Equal(t, "OFFLINE", response.Data)
	})

	t.Run("Unknown schema", func(t *testing.T) {
		response, err := newTestClient().Schema("unknown").From("users").Select("*", nil).Execute(ctx)

		require.NoError(t, err)
		require.NotNil(t, response.Error)
		assert.Equal(t, "PGRST106", response.Error.Code)
	})
}

func TestIntegration_RpcOptions(t *testing.T) {
	ctx := context.Background()
	args := row{"name_param": "kiwicopple"}

	t.Run("Get", func(t *testing.T) {
		response, err := testClient.Rpc("get_status", args, &RpcOptions{Get: true}).Execute(ctx)

		requireSuccess(t, response, err)
		assert.Equal(t, "OFFLINE", response.Data)
	})

	t.Run("Head returns the count without data", func(t *testing.T) {
		response, err := testClient.Rpc("get_status", args, &RpcOptions{Head: true, Count: "exact"}).Execute(ctx)

		requireSuccess(t, response, err)
		assert.Nil(t, response.Data)
		require.NotNil(t, response.Count)
		assert.Equal(t, int64(1), *response.Count)
	})

	t.Run("RpcWithError", func(t *testing.T) {
		result, err := testClient.RpcWithError("get_status", "", args)
		require.NoError(t, err)
		assert.Equal(t, `"OFFLINE"`, result)

		_, err = testClient.RpcWithError("unknown_function", "", nil)
		var postgrestErr *PostgrestError
		require.ErrorAs(t, err, &postgrestErr)
		assert.Equal(t, "PGRST202", postgrestErr.Code)
	})
}

func TestIntegration_ExecuteTo(t *testing.T) {
	var users []struct {
		Username string `json:"username"`
		Status   string `json:"status"`
	}
	count, err := testClient.
		From("users").
		Select("username, status", &SelectOptions{Count: "exact"}).
		Eq("username", "supabot").
		ExecuteTo(context.Background(), &users)

	require.NoError(t, err)
	require.Len(t, users, 1)
	assert.Equal(t, "supabot", users[0].Username)
	assert.Equal(t, "ONLINE", users[0].Status)
	require.NotNil(t, count)
	assert.Equal(t, int64(1), *count)
}

func TestIntegration_ThrowOnError(t *testing.T) {
	_, err := testClient.From("unknown_table").Select("*", nil).ThrowOnError().Execute(context.Background())

	var postgrestErr *PostgrestError
	require.ErrorAs(t, err, &postgrestErr)
	assert.Equal(t, "PGRST205", postgrestErr.Code)
}
