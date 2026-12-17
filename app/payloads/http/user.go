package httppayloads

import "time"

type UpdateUserPrefsRequest map[string]any

type User struct {
	Name          string    `json:"names"`
	Email         string    `json:"email"`
	CreatedAt     time.Time `json:"createdAt"`
	Id            string    `json:"id"`
	EmailVerified bool      `json:"emailVerified"`
	UpdatedAt     time.Time `json:"updatedAt"`
}
