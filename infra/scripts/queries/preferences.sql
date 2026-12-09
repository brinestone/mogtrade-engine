-- name: GetUserPreferences :one
SELECT user_id, language, theme, timezone, date_format, currency, created_at, updated_at
FROM user_preferences
WHERE user_id = $1
LIMIT 1;

-- name: UpsertUserPreferences :exec
INSERT INTO user_preferences (user_id, language, theme, timezone, date_format, currency, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, now(), now())
ON CONFLICT (user_id) DO UPDATE SET
    language = EXCLUDED.language,
    theme = EXCLUDED.theme,
    timezone = EXCLUDED.timezone,
    date_format = EXCLUDED.date_format,
    currency = EXCLUDED.currency,
    updated_at = now();

-- name: UpdateUserPreferencesPartial :exec
UPDATE user_preferences
SET
    language = COALESCE($2, language),
    theme = COALESCE($3, theme),
    timezone = COALESCE($4, timezone),
    date_format = COALESCE($5, date_format),
    currency = COALESCE($6, currency),
    updated_at = now()
WHERE user_id = $1;