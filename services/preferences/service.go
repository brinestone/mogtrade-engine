package preferences

import (
	"context"
	"errors"

	"github.com/brinestone/mogtrade/infra/db"
)

var (
	ErrPreferencesNotFound = errors.New("preferences not found")
)

type Preferences struct {
	UserID     string
	Language   string
	Theme      string
	Timezone   string
	DateFormat string
	Currency   string
	CreatedAt  string
	UpdatedAt  string
}

type GetPreferencesParams struct {
	UserID string
}

func GetPreferences(ctx context.Context, q *db.Queries, p GetPreferencesParams) (Preferences, error) {
	pref, err := q.GetUserPreferences(ctx, p.UserID)
	if err != nil {
		// If not found, return defaults
		return Preferences{
			UserID:     p.UserID,
			Language:   "en",
			Theme:      "system",
			Timezone:   "UTC",
			DateFormat: "YYYY-MM-DD",
			Currency:   "USD",
		}, nil
	}

	return Preferences{
		UserID:     pref.UserID,
		Language:   pref.Language,
		Theme:      pref.Theme,
		Timezone:   pref.Timezone,
		DateFormat: pref.DateFormat,
		Currency:   pref.Currency,
		CreatedAt:  pref.CreatedAt.Time.Format("2006-01-02T15:04:05Z"),
		UpdatedAt:  pref.UpdatedAt.Time.Format("2006-01-02T15:04:05Z"),
	}, nil
}

type UpdatePreferencesParams struct {
	UserID     string
	Language   *string
	Theme      *string
	Timezone   *string
	DateFormat *string
	Currency   *string
}

func UpdatePreferences(ctx context.Context, q *db.Queries, p UpdatePreferencesParams) (Preferences, error) {
	// First, get current preferences (or defaults)
	current, err := GetPreferences(ctx, q, GetPreferencesParams{UserID: p.UserID})
	if err != nil {
		return Preferences{}, err
	}

	// Apply updates
	if p.Language != nil {
		current.Language = *p.Language
	}
	if p.Theme != nil {
		current.Theme = *p.Theme
	}
	if p.Timezone != nil {
		current.Timezone = *p.Timezone
	}
	if p.DateFormat != nil {
		current.DateFormat = *p.DateFormat
	}
	if p.Currency != nil {
		current.Currency = *p.Currency
	}

	// Upsert
	err = q.UpsertUserPreferences(ctx, db.UpsertUserPreferencesParams{
		UserID:     current.UserID,
		Language:   current.Language,
		Theme:      current.Theme,
		Timezone:   current.Timezone,
		DateFormat: current.DateFormat,
		Currency:   current.Currency,
	})
	if err != nil {
		return Preferences{}, err
	}

	// Return updated
	return GetPreferences(ctx, q, GetPreferencesParams{UserID: p.UserID})
}