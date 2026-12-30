package explain_test

import "os"

// zigHome is the home directory whose managed zig store the tests use.
func zigHome() string {
	h, _ := os.UserHomeDir()
	return h
}
