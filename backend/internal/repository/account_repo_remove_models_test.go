//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
)

func TestRemoveAccountExplicitModels_LocksRowPatchesOnlyModelMappingAndPreservesBillingProbe(t *testing.T) {
	t.Parallel()

	var queries []string
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(grokCatalogQueryCapture{queries: &queries}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	cache := &grokCatalogCacheSpy{}
	repo := newAccountRepositoryWithSQL(client, db, cache)

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT platform, COALESCE\(credentials, '\{\}'::jsonb\), COALESCE\(extra, '\{\}'::jsonb\).*FROM accounts.*WHERE id = \$1 AND deleted_at IS NULL.*FOR UPDATE`).
		WithArgs(int64(77)).
		WillReturnRows(sqlmock.NewRows([]string{"platform", "credentials", "extra"}).
			AddRow(
				service.PlatformAnthropic,
				[]byte(`{"api_key":"sk-rotated-live","refresh_token":"rt-rotated-live","access_token":"at-rotated-live","model_mapping":{"claude-sonnet-4-6":"claude-sonnet-4-6","claude-bad":"claude-bad","claude-*":"claude-sonnet-4-6"}}`),
				[]byte(`{"upstream_billing_probe":{"status":"ok","rate":1.25}}`),
			))

	mock.ExpectExec(`(?s)UPDATE accounts\s+SET credentials = jsonb_set\(COALESCE\(credentials, '\{\}'::jsonb\), '\{model_mapping\}', \$1::jsonb, true\),\s+updated_at = NOW\(\)\s+WHERE id = \$2 AND deleted_at IS NULL`).
		WithArgs(sqlmock.AnyArg(), int64(77)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO scheduler_outbox")).
		WithArgs(service.SchedulerOutboxEventAccountChanged, int64(77), nil, nil, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	// Post-commit single-account cache sync
	mock.ExpectQuery(`(?s)SELECT .* FROM "accounts" WHERE .*`).
		WithArgs(int64(77)).
		WillReturnRows(updatedAccountRows(77, `{"upstream_billing_probe":{"status":"ok","rate":1.25}}`))
	mock.ExpectQuery(`(?s)account_groups`).
		WillReturnRows(sqlmock.NewRows([]string{"account_id", "group_id", "priority", "created_at"}))

	res, err := repo.RemoveAccountExplicitModels(context.Background(), 77, []string{"claude-bad", "claude-*", "missing"})
	require.NoError(t, err)
	require.Equal(t, []string{"claude-bad"}, res.RemovedModels)
	require.Equal(t, 2, res.RemainingCount)
	require.Equal(t, 2, res.ExplicitTotalCount)
	require.Equal(t, "model_mapping", res.ExplicitSource)
	require.Equal(t, []string{"claude-sonnet-4-6"}, res.ExplicitModels)
	require.Equal(t, []string{"claude-*"}, res.WildcardModels)
	require.Len(t, res.SkippedModels, 2)
	require.Equal(t, 1, cache.setAccounts)
	require.NotNil(t, cache.lastAccount)
	require.NotNil(t, cache.lastAccount.Extra["upstream_billing_probe"], "upstream_billing_probe must remain untouched")
	require.NoError(t, mock.ExpectationsWereMet())

	// Verify UPDATE SQL strictly used jsonb_set on {model_mapping} and never touched extra or secrets.
	var updateSQL string
	for _, q := range queries {
		if regexp.MustCompile(`(?i)^\s*UPDATE\s+accounts`).MatchString(q) {
			updateSQL = q
			break
		}
	}
	require.NotEmpty(t, updateSQL)
	require.Contains(t, updateSQL, "jsonb_set(COALESCE(credentials, '{}'::jsonb), '{model_mapping}'")
	require.NotContains(t, updateSQL, "upstream_billing_probe")
	require.NotContains(t, updateSQL, "extra =")
}

func TestRemoveAccountExplicitModels_AllowedModelsDeduplicatesAndPatchesOnlyAllowedModels(t *testing.T) {
	t.Parallel()

	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	repo := newAccountRepositoryWithSQL(client, db, nil)

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT platform, COALESCE\(credentials, '\{\}'::jsonb\), COALESCE\(extra, '\{\}'::jsonb\).*FOR UPDATE`).
		WithArgs(int64(88)).
		WillReturnRows(sqlmock.NewRows([]string{"platform", "credentials", "extra"}).
			AddRow(
				service.PlatformTypeSafe,
				[]byte(`{"api_key":"ts-live-key"}`),
				[]byte(`{"allowed_models":["jev-a","jev-a","jev-b"],"upstream_billing_probe":{"status":"ok"}}`),
			))

	expectedPayload, err := json.Marshal([]any{"jev-b"})
	require.NoError(t, err)
	mock.ExpectExec(`(?s)UPDATE accounts\s+SET extra = jsonb_set\(COALESCE\(extra, '\{\}'::jsonb\), '\{allowed_models\}', \$1::jsonb, true\),\s+updated_at = NOW\(\)\s+WHERE id = \$2 AND deleted_at IS NULL`).
		WithArgs(string(expectedPayload), int64(88)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO scheduler_outbox")).
		WithArgs(service.SchedulerOutboxEventAccountChanged, int64(88), nil, nil, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	res, err := repo.RemoveAccountExplicitModels(context.Background(), 88, []string{"jev-a"})
	require.NoError(t, err)
	require.Equal(t, []string{"jev-a"}, res.RemovedModels)
	require.Equal(t, 1, res.RemainingCount)
	require.Equal(t, 1, res.ExplicitTotalCount)
	require.Equal(t, "allowed_models", res.ExplicitSource)
	require.Equal(t, []string{"jev-b"}, res.ExplicitModels)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRemoveAccountExplicitModels_RejectsMalformedStructuresAndEmptyMappingWithoutWriting(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		platform   string
		credsJSON  string
		extraJSON  string
		modelIDs   []string
		wantReason string
	}{
		{
			name:       "non-string model_mapping value",
			platform:   service.PlatformOpenAI,
			credsJSON:  `{"api_key":"sk","model_mapping":{"gpt-5":"gpt-5","bad":123}}`,
			extraJSON:  `{}`,
			modelIDs:   []string{"gpt-5"},
			wantReason: "ACCOUNT_INVALID_MODEL_MAPPING",
		},
		{
			name:       "blank key in model_mapping",
			platform:   service.PlatformOpenAI,
			credsJSON:  `{"api_key":"sk","model_mapping":{" ":"gpt-5","gpt-5":"gpt-5"}}`,
			extraJSON:  `{}`,
			modelIDs:   []string{"gpt-5"},
			wantReason: "ACCOUNT_INVALID_MODEL_MAPPING",
		},
		{
			name:       "non-string allowed_models entry",
			platform:   service.PlatformTypeSafe,
			credsJSON:  `{"api_key":"sk"}`,
			extraJSON:  `{"allowed_models":["jev-a",42]}`,
			modelIDs:   []string{"jev-a"},
			wantReason: "ACCOUNT_INVALID_ALLOWED_MODELS",
		},
		{
			name:       "removing all explicit entries blocked",
			platform:   service.PlatformOpenAI,
			credsJSON:  `{"api_key":"sk","model_mapping":{"gpt-5":"gpt-5"}}`,
			extraJSON:  `{}`,
			modelIDs:   []string{"gpt-5"},
			wantReason: "ACCOUNT_MODEL_MAPPING_CANNOT_BE_EMPTY",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
			t.Cleanup(func() { _ = client.Close() })
			repo := newAccountRepositoryWithSQL(client, db, nil)

			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)SELECT platform, COALESCE\(credentials, '\{\}'::jsonb\), COALESCE\(extra, '\{\}'::jsonb\).*FOR UPDATE`).
				WithArgs(int64(99)).
				WillReturnRows(sqlmock.NewRows([]string{"platform", "credentials", "extra"}).
					AddRow(tc.platform, []byte(tc.credsJSON), []byte(tc.extraJSON)))
			mock.ExpectRollback()

			_, err = repo.RemoveAccountExplicitModels(context.Background(), 99, tc.modelIDs)
			require.Error(t, err)
			require.Equal(t, tc.wantReason, infraerrors.Reason(err))
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestUpdateOAuthCredentialsIfUnchanged_GeminiAndAntigravityAtomicCASAndOutbox(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		platform     string
		expectedType string
	}{
		{name: "gemini oauth", platform: service.PlatformGemini, expectedType: service.AccountTypeOAuth},
		{name: "antigravity oauth", platform: service.PlatformAntigravity, expectedType: service.AccountTypeOAuth},
		{name: "anthropic setup-token", platform: service.PlatformAnthropic, expectedType: service.AccountTypeSetupToken},
		{name: "anthropic oauth", platform: service.PlatformAnthropic, expectedType: service.AccountTypeOAuth},
	}

	for _, tc := range cases {
		t.Run(tc.name+" applies when unchanged and misses when stale", func(t *testing.T) {
			t.Parallel()
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
			t.Cleanup(func() { _ = client.Close() })
			repo := newAccountRepositoryWithSQL(client, db, nil)

			expectedCreds := map[string]any{
				"access_token":  "old-at",
				"refresh_token": "rt-1",
				"model_mapping": map[string]any{"b": "b"},
			}
			newCreds := map[string]any{
				"access_token":  "new-at",
				"refresh_token": "rt-1",
				"model_mapping": map[string]any{"b": "b"},
			}

			// 1. Stale credentials (0 rows updated -> applied=false)
			mock.ExpectExec(`(?s)WITH updated AS \(\s*UPDATE accounts AS a\s+SET credentials = \$1::jsonb,\s+updated_at = NOW\(\)\s+WHERE a\.id = \$2.*AND a\.platform = \$3.*AND a\.type = \$4.*AND a\.credentials = \$5::jsonb.*INSERT INTO scheduler_outbox`).
				WithArgs(sqlmock.AnyArg(), int64(55), tc.platform, tc.expectedType, sqlmock.AnyArg(), nil, service.SchedulerOutboxEventAccountChanged).
				WillReturnResult(sqlmock.NewResult(0, 0))

			applied, err := repo.UpdateOAuthCredentialsIfUnchanged(context.Background(), 55, tc.platform, tc.expectedType, expectedCreds, nil, newCreds)
			require.NoError(t, err)
			require.False(t, applied)

			// 2. Matching credentials (1 row updated -> applied=true)
			mock.ExpectExec(`(?s)WITH updated AS \(\s*UPDATE accounts AS a\s+SET credentials = \$1::jsonb,\s+updated_at = NOW\(\)\s+WHERE a\.id = \$2.*AND a\.platform = \$3.*AND a\.type = \$4.*AND a\.credentials = \$5::jsonb.*INSERT INTO scheduler_outbox`).
				WithArgs(sqlmock.AnyArg(), int64(55), tc.platform, tc.expectedType, sqlmock.AnyArg(), nil, service.SchedulerOutboxEventAccountChanged).
				WillReturnResult(sqlmock.NewResult(0, 1))

			applied, err = repo.UpdateOAuthCredentialsIfUnchanged(context.Background(), 55, tc.platform, tc.expectedType, expectedCreds, nil, newCreds)
			require.NoError(t, err)
			require.True(t, applied)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}

	t.Run("rejects unsupported platform/type combination without executing SQL", func(t *testing.T) {
		t.Parallel()
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
		t.Cleanup(func() { _ = client.Close() })
		repo := newAccountRepositoryWithSQL(client, db, nil)

		applied, err := repo.UpdateOAuthCredentialsIfUnchanged(
			context.Background(),
			55,
			service.PlatformGemini,
			service.AccountTypeSetupToken,
			map[string]any{"access_token": "old"},
			nil,
			map[string]any{"access_token": "new"},
		)
		require.Error(t, err)
		require.False(t, applied)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestBackfillOAuthProjectIDIfMissing_PatchesOnlyProjectIDAndTierIDAtomically(t *testing.T) {
	t.Parallel()

	for _, platform := range []string{service.PlatformGemini, service.PlatformAntigravity} {
		t.Run(platform+" patches via jsonb_set when unchanged and skips when rotated", func(t *testing.T) {
			t.Parallel()
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
			t.Cleanup(func() { _ = client.Close() })
			repo := newAccountRepositoryWithSQL(client, db, nil)

			// 1. Rotated refresh_token / millisecond _token_version -> 0 rows affected
			// Explicitly assert $5::bigint = 0 and $5::bigint casts so PostgreSQL
			// PREPARE infers bigint rather than integer for UnixMilli() values.
			const (
				initialMillis int64 = 1730000000000
				currentMillis int64 = 1730000001234
			)
			mock.ExpectExec(`(?s)WITH updated AS \(\s*UPDATE accounts AS a\s+SET credentials = CASE.*jsonb_set.*\{project_id\}.*WHERE a\.id = \$1.*AND a\.platform = \$2.*AND a\.type = \$3.*project_id.*refresh_token.*\$5::bigint = 0.*::bigint = \$5::bigint.*\$8::text = ''.*access_token.*INSERT INTO scheduler_outbox`).
				WithArgs(int64(66), platform, service.AccountTypeOAuth, "rt-initial", initialMillis, "proj-1", "gcp_standard", "at-old", service.SchedulerOutboxEventAccountChanged).
				WillReturnResult(sqlmock.NewResult(0, 0))

			applied, err := repo.BackfillOAuthProjectIDIfMissing(context.Background(), 66, platform, "at-old", "rt-initial", initialMillis, "proj-1", "gcp_standard")
			require.NoError(t, err)
			require.False(t, applied)

			// 2. Unchanged identity with millisecond _token_version & empty project_id -> 1 row affected + outbox
			mock.ExpectExec(`(?s)WITH updated AS \(\s*UPDATE accounts AS a\s+SET credentials = CASE.*jsonb_set.*\{project_id\}.*\$5::bigint = 0.*::bigint = \$5::bigint.*INSERT INTO scheduler_outbox`).
				WithArgs(int64(66), platform, service.AccountTypeOAuth, "rt-current", currentMillis, "proj-1", "", "at-live", service.SchedulerOutboxEventAccountChanged).
				WillReturnResult(sqlmock.NewResult(0, 1))

			applied, err = repo.BackfillOAuthProjectIDIfMissing(context.Background(), 66, platform, "at-live", "rt-current", currentMillis, "proj-1", "")
			require.NoError(t, err)
			require.True(t, applied)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
