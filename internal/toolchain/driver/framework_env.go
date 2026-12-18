package driver

import (
	"fmt"
	"strings"
)

func validateToolEnvNames(names []string) []error {
	var errors []error
	seen := map[string]bool{}
	for _, name := range names {
		valid := name != ""
		for i, c := range name {
			if c != '_' && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(i > 0 && c >= '0' && c <= '9') {
				valid = false
			}
		}
		if !valid {
			errors = append(errors, fmt.Errorf("Tool env entry %q must be an environment variable name", name))
		} else if strings.HasPrefix(strings.ToUpper(name), "KIGUMI_SECRET_") || strings.HasPrefix(strings.ToUpper(name), "KIGUMI_TARGET_") {
			errors = append(errors, fmt.Errorf("Tool env entry %q is reserved", name))
		} else if seen[name] {
			errors = append(errors, fmt.Errorf("Tool env entry %q is declared twice", name))
		}
		seen[name] = true
	}
	return errors
}

func declaredToolEnv(source, names []string) []string {
	values := map[string]string{}
	for _, entry := range source {
		if name, _, ok := strings.Cut(entry, "="); ok {
			values[name] = entry
		}
	}
	var env []string
	for _, name := range names {
		if value, ok := values[name]; ok {
			env = append(env, value)
		}
	}
	return env
}
