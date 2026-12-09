package httppayloads

type UserPreferences struct {
	Language   string `json:"language"`
	Theme      string `json:"theme"`
	Timezone   string `json:"timezone"`
	DateFormat string `json:"dateFormat"`
	Currency   string `json:"currency"`
}

type GetUserPreferencesResponse struct {
	Preferences UserPreferences `json:"preferences"`
}

type UpdateUserPreferencesRequest struct {
	Language   *string `json:"language,omitempty"`
	Theme      *string `json:"theme,omitempty"`
	Timezone   *string `json:"timezone,omitempty"`
	DateFormat *string `json:"dateFormat,omitempty"`
	Currency   *string `json:"currency,omitempty"`
}

type UpdateUserPreferencesResponse struct {
	Preferences UserPreferences `json:"preferences"`
}