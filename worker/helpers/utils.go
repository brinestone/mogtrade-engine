package helpers

import "os"

func IsDevelopment() bool {
	return os.Getenv("GO_ENV") == "development"
}
